// Reads the system plugins: the signed bundles the server embeds, with the
// platforms.yaml kept next to each plugin's source. Everything on the website
// about a plugin comes through here.
import { createHash, createPublicKey, verify as edVerify } from "node:crypto";
import { readFileSync, readdirSync, existsSync } from "node:fs";
import path from "node:path";
import { Manifest, type Os, PluginPlatforms, REPO, readYaml } from "../src/lib/data.ts";
import { must } from "../src/lib/util.ts";

export const EMBEDDED = path.join(REPO, "internal/server/sysplugins/embedded/system-plugins");
const SOURCES = path.join(REPO, "examples/plugins/system");

/** One <id>/<version> directory. */
export interface Bundle { dir: string; id: string; version: string; os: Os[]; manifest: Manifest }
/** The newest version of a plugin, with all there are, newest first. */
export interface Package extends Bundle { versions: string[] }
export interface SystemPlugin extends Package { platforms: PluginPlatforms }

/** The platforms.yaml in the source of a plugin, if there is one. */
const platformsOf = (name: string): PluginPlatforms => {
    const file = path.join(SOURCES, name, "platforms.yaml");
    return existsSync(file) ? readYaml(PluginPlatforms, file) : {};
};
export const short = (id: string) => id.replace("com.platypus.", "");
export const byVersion = (a: string, b: string) => a.localeCompare(b, "en", { numeric: true });

// readBundle reads one <id>/<version> directory: manifest, wasm, signature.
export function readBundle(dir: string): Bundle {
    const manifest = readYaml(Manifest, path.join(dir, "plugin.yaml"));
    return { dir, id: manifest.id, version: manifest.version, os: manifest.runtime.os_targets ?? [], manifest };
}

// readTree returns the newest version of every plugin in <root>/<id>/<version>,
// with the older ones in `versions`.
export function readTree(root: string): Package[] {
    if (!existsSync(root)) return [];
    return readdirSync(root, { withFileTypes: true })
        .filter((d) => d.isDirectory())
        .map(({ name }) => {
            const versions = readdirSync(path.join(root, name)).sort(byVersion).reverse();
            return { ...readBundle(path.join(root, name, must(versions[0], `a version in ${path.join(root, name)}`))), versions };
        })
        .sort((a, b) => a.id.localeCompare(b.id));
}

export const systemPlugins = (): SystemPlugin[] => readTree(EMBEDDED).map((p) => ({ ...p, platforms: platformsOf(short(p.id)) }));

// sourcePlugins lists the plugins in the source tree, whether the server ships
// them or not.
export function sourcePlugins() {
    return readdirSync(SOURCES).filter((name) => existsSync(path.join(SOURCES, name, "plugin.yaml")))
        .map((name) => ({ name, version: readYaml(Manifest.pick({ version: true }), path.join(SOURCES, name, "plugin.yaml")).version, feature: platformsOf(name).feature }));
}

// keyIDs spells the id of a key, the second line of a .pub file, in the two
// ways manifests do: as minisign(1) prints it and as platypus-cli does.
export function keyIDs(publicKey: string): [string, string] {
    const id = Buffer.from(publicKey, "base64").subarray(2, 10), hex = (b: Buffer) => b.toString("hex").toUpperCase();
    return [hex(Buffer.from(id).reverse()), hex(id)];
}

// verify checks one bundle the way a server and an agent do: the wasm has the
// publisher's minisign signature, whose trusted comment has the sha256 of
// plugin.yaml, and the manifest names that key (VerifyPackage in
// internal/agent/plugin/package.go). It throws on the first thing wrong and
// returns what the index needs.
export function verify({ dir, id, version, manifest }: Bundle, pubFile: string) {
    const fail = (why: string) => { throw new Error(`${id} ${version}: ${why}`); };
    const pubText = readFileSync(pubFile, "utf8");
    const lineOf = (text: string, n: number) => text.split("\n")[n] ?? "";
    const line = (text: string, n: number) => Buffer.from(lineOf(text, n), "base64");
    const pub = line(pubText, 1);
    if (pub.length !== 42 || pub.subarray(0, 2).toString() !== "Ed") fail("the public key is not a minisign key");
    const wasmName = manifest.runtime.entry;
    const wasm = readFileSync(path.join(dir, wasmName));
    const sigText = readFileSync(path.join(dir, manifest.signature.sig_file ?? `${wasmName}.minisig`), "utf8");
    if (sigText.split("\n").length < 4) fail("the signature is not a minisign signature");
    const sig = line(sigText, 1);
    const ids = keyIDs(lineOf(pubText, 1));
    if (!sig.subarray(2, 10).equals(pub.subarray(2, 10))) fail("signed with another key than the publisher's");
    if (!ids.includes(String(manifest.signature.key_id).toUpperCase())) fail("the manifest names another key");
    const key = createPublicKey({ key: Buffer.concat([Buffer.from("302a300506032b6570032100", "hex"), pub.subarray(10)]), format: "der", type: "spki" });
    const signed = sig.subarray(0, 2).toString() === "ED" ? createHash("blake2b512").update(wasm).digest() : wasm;
    if (!edVerify(null, signed, key, sig.subarray(10))) fail("the signature does not match the wasm");
    const comment = Buffer.from(lineOf(sigText, 2).replace(/^trusted comment: /, ""));
    if (!edVerify(null, Buffer.concat([sig.subarray(10), comment]), key, line(sigText, 3))) fail("the trusted comment was changed");
    const sha256 = (b: Buffer) => createHash("sha256").update(b).digest("hex");
    const manifestSHA256 = sha256(readFileSync(path.join(dir, "plugin.yaml")));
    if (!comment.toString().startsWith("platypus-plugin:")) fail("the signature does not cover plugin.yaml: sign again with platypus-cli plugin sign --manifest");
    if (comment.toString() !== `platypus-plugin:1 ${id}@${version} manifest-sha256:${manifestSHA256}`) fail("the signature is for another plugin.yaml");
    return {
        keyID: ids[0], wasmName, sigName: manifest.signature.sig_file ?? `${wasmName}.minisig`,
        wasmSHA256: sha256(wasm), manifestSHA256,
        pubkeyB64: Buffer.from(pubText).toString("base64"),
    };
}
