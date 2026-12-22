// Reads the system plugins: the signed bundles the server embeds, with the
// platforms.yaml kept next to each plugin's source. Everything on the website
// about a plugin comes through here.
import { createHash, createPublicKey, verify as edVerify } from "node:crypto";
import { readFileSync, readdirSync, existsSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";

// From the working directory (pnpm sets it): Astro moves this file when it bundles.
export const REPO = path.resolve(process.cwd(), "..");
export const EMBEDDED = path.join(REPO, "internal/server/sysplugins/embedded/system-plugins");
const SOURCES = path.join(REPO, "examples/plugins/system");

const yaml = (file) => load(readFileSync(file, "utf8")) ?? {};
export const byVersion = (a, b) => a.localeCompare(b, "en", { numeric: true });

// readBundle reads one <id>/<version> directory: manifest, wasm, signature.
export function readBundle(dir) {
    const manifest = yaml(path.join(dir, "plugin.yaml"));
    return { dir, id: manifest.id, version: manifest.version, os: manifest.runtime.os_targets ?? [], manifest };
}

// readTree returns the newest version of every plugin in <root>/<id>/<version>,
// with the older ones in `versions`.
export function readTree(root) {
    if (!existsSync(root)) return [];
    return readdirSync(root, { withFileTypes: true })
        .filter((d) => d.isDirectory())
        .map(({ name }) => {
            const versions = readdirSync(path.join(root, name)).sort(byVersion).reverse();
            return { ...readBundle(path.join(root, name, versions[0])), versions };
        })
        .sort((a, b) => a.id.localeCompare(b.id));
}

export function systemPlugins() {
    return readTree(EMBEDDED).map((p) => {
        const file = path.join(SOURCES, p.id.replace("com.platypus.", ""), "platforms.yaml");
        return { ...p, builtin: true, platforms: existsSync(file) ? yaml(file) : {} };
    });
}

// sourcePlugins lists the plugins in the source tree, whether the server ships
// them or not.
export function sourcePlugins() {
    return readdirSync(SOURCES).filter((name) => existsSync(path.join(SOURCES, name, "plugin.yaml"))).map((name) => {
        const file = path.join(SOURCES, name, "platforms.yaml");
        return { name, version: yaml(path.join(SOURCES, name, "plugin.yaml")).version, ...(existsSync(file) ? yaml(file) : {}) };
    });
}

// keyIDs spells the id of a key, the second line of a .pub file, in the two
// ways manifests do: as minisign(1) prints it and as platypus-cli does.
export function keyIDs(publicKey) {
    const id = Buffer.from(publicKey, "base64").subarray(2, 10);
    return [Buffer.from(id).reverse(), id].map((b) => b.toString("hex").toUpperCase());
}

// coversManifest tells whether the signature of a verified bundle is for
// plugin.yaml too, or made the old way, over the wasm only.
export const coversManifest = ({ dir, manifest }) => readFileSync(path.join(dir, manifest.signature.sig_file), "utf8").split("\n")[2].startsWith("trusted comment: platypus-plugin:");

// verify checks one bundle the way a server and an agent do: the wasm has the
// publisher's minisign signature, whose trusted comment has the sha256 of
// plugin.yaml, and the manifest names that key (VerifyPackage in
// internal/agent/plugin/package.go). It throws on the first thing wrong and
// returns what the index needs.
export function verify({ dir, id, version, manifest }, pubFile) {
    const fail = (why) => { throw new Error(`${id} ${version}: ${why}`); };
    const pubText = readFileSync(pubFile, "utf8");
    const line = (text, n) => Buffer.from(text.split("\n")[n], "base64");
    const pub = line(pubText, 1);
    if (pub.length !== 42 || pub.subarray(0, 2).toString() !== "Ed") fail("the public key is not a minisign key");
    const wasmName = manifest.runtime.entry;
    const wasm = readFileSync(path.join(dir, wasmName));
    const sigText = readFileSync(path.join(dir, manifest.signature.sig_file ?? `${wasmName}.minisig`), "utf8");
    if (sigText.split("\n").length < 4) fail("the signature is not a minisign signature");
    const sig = line(sigText, 1);
    const ids = keyIDs(pubText.split("\n")[1]);
    if (!sig.subarray(2, 10).equals(pub.subarray(2, 10))) fail("signed with another key than the publisher's");
    if (!ids.includes(String(manifest.signature.key_id).toUpperCase())) fail("the manifest names another key");
    const key = createPublicKey({ key: Buffer.concat([Buffer.from("302a300506032b6570032100", "hex"), pub.subarray(10)]), format: "der", type: "spki" });
    const signed = sig.subarray(0, 2).toString() === "ED" ? createHash("blake2b512").update(wasm).digest() : wasm;
    if (!edVerify(null, signed, key, sig.subarray(10))) fail("the signature does not match the wasm");
    const comment = Buffer.from(sigText.split("\n")[2].replace(/^trusted comment: /, ""));
    if (!edVerify(null, Buffer.concat([sig.subarray(10), comment]), key, line(sigText, 3))) fail("the trusted comment was changed");
    const sha256 = (b) => createHash("sha256").update(b).digest("hex");
    const manifestSHA256 = sha256(readFileSync(path.join(dir, "plugin.yaml")));
    const manifestSigned = coversManifest({ dir, manifest });
    if (manifestSigned && comment.toString() !== `platypus-plugin:1 ${id}@${version} manifest-sha256:${manifestSHA256}`) fail("the signature is for another plugin.yaml");
    return {
        manifestSigned,
        keyID: ids[0], wasmName, sigName: manifest.signature.sig_file ?? `${wasmName}.minisig`,
        wasmSHA256: sha256(wasm), manifestSHA256,
        pubkeyB64: Buffer.from(pubText).toString("base64"),
    };
}
