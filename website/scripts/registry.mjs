// Reads the registry, website/registry/<id>.yaml, and the signed index made
// from it, data/plugin-index.json, and gets the packages that one of them lists
// into .registry/<id>/<version>/, checked. The check of a submission takes the
// registry; the build takes the index, so what is merged appears once the owner
// has signed it (docs/design/plugin-directory.md).
//
// Everything in an entry and in a package was written by a stranger: it is
// data. Nothing of it is executed, and no name of theirs becomes a path before
// it was looked at.
import { createHash } from "node:crypto";
import { existsSync, lstatSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { Ajv } from "ajv";
import { load } from "js-yaml";
import { SITE } from "../site.config.mjs";
import { download } from "./download.mjs";
import { EMBEDDED, REPO, byVersion, keyIDs, readBundle, verify } from "./plugins.mjs";

export const ENTRIES = path.join(REPO, "website/registry");
export const FETCHED = path.join(REPO, "website/.registry");
export const INDEX = path.join(REPO, "website/data/plugin-index.json");

// safe makes a stranger's text harmless in a log and a terminal: one line, no
// control or invisible characters, no command of the CI (those that start a
// line are prevented by starting every line with a text of ours). With `ascii`,
// letters that only look like others show up as well.
export const safe = (text, ascii) => String(text)
    .replace(ascii ? /[^ -~]/gu : /[\p{C}\p{Zl}\p{Zp}]/gu, (c) => `\\u{${c.codePointAt(0).toString(16)}}`)
    .replaceAll("##[", "## [");

// What an agent takes, internal/agent/plugin/install_receive.go. It takes a wasm
// of 64 MiB, but Cloudflare serves no file above 25.
const LIMITS = { manifest: 1 << 20, wasm: 20 << 20, signature: 8 << 10 };

const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
const validate = new Ajv({ allErrors: true }).compile(JSON.parse(readFileSync(path.join(ENTRIES, "schema.json"), "utf8")));

export function parseEntry(name, text) {
    if (text.length > 1 << 16) throw new Error("the file is larger than 64 KiB");
    const entry = load(text);
    if (!validate(entry)) throw new Error(validate.errors.map((e) => `${e.instancePath || "the file"} ${e.message}`).join("; "));
    if (name !== `${entry.id}.yaml`) throw new Error(`the file must be named ${entry.id}.yaml`);
    const account = entry.id.split(".")[2];
    if (entry.repository.split("/")[3].toLowerCase() !== account) throw new Error(`the repository must be one of the GitHub account ${account}, which is in the id`);
    const versions = [...entry.versions, ...(entry.withdrawn ?? [])].map((v) => v.version);
    if (!versions.length) throw new Error("it has no version");
    if (new Set(versions).size !== versions.length) throw new Error("a version is listed twice");
    for (const w of entry.withdrawn ?? []) checkText(w.reason, "reason");
    return entry;
}

// readEntries returns { entries, wrong }: one bad file does not hide the others.
export function readEntries(dir = ENTRIES) {
    const entries = [], wrong = [], owners = new Map();
    const system = readFileSync(path.join(EMBEDDED, "publisher.pub"), "utf8").split("\n")[1];
    for (const id of keyIDs(system)) owners.set(id, { key: system, who: "Platypus itself" });
    for (const name of readdirSync(dir).filter((n) => n !== "schema.json").sort()) {
        try {
            if (!lstatSync(path.join(dir, name)).isFile()) throw new Error("not a file");
            const entry = parseEntry(name, readFileSync(path.join(dir, name), "utf8"));
            // Agents and servers keep one key per key id and refuse another one.
            for (const id of keyIDs(entry.public_key)) {
                const owner = owners.get(id) ?? { key: entry.public_key, who: entry.id };
                if (owner.key !== entry.public_key || owner.key === system) throw new Error(`the key id ${id} belongs to ${owner.who}`);
                owners.set(id, owner);
            }
            entries.push(entry);
        } catch (e) { wrong.push(`${name}: ${e.message}`); }
    }
    return { entries, wrong };
}

export const readIndex = (file = INDEX) => (existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : { plugins: [] });

// indexed returns what the index lists in the form of registry entries. The
// address at the author is known while the registry has the version.
export function indexed(index, entries) {
    const by = Map.groupBy(index.plugins, (p) => p.plugin_id);
    return [...by].map(([id, plugins]) => ({
        id, category: plugins[0].tags[0], repository: plugins[0].repository,
        public_key: Buffer.from(plugins[0].publisher_pubkey_b64, "base64").toString("utf8").split("\n")[1],
        versions: plugins.map((p) => {
            const known = entries.find((e) => e.id === id)?.versions.find((v) => v.version === p.version);
            const file = (what) => ({ sha256: p[`${what}_sha256_hex`], url: known?.[what].url });
            return { version: p.version, manifest: file("manifest"), wasm: file("wasm"), signature: file("signature") };
        }),
    }));
}

// Text that shows as something else than it is: control characters and the
// invisible ones that turn the direction of writing.
const hidden = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u;
function checkText(value, where, seen = new Set()) {
    if (typeof value === "string" && hidden.test(where.endsWith("description") ? value.replace(/[\n\t]/g, " ") : value)) throw new Error(`${where} has invisible characters`);
    if (typeof value !== "object" || value === null || seen.has(value)) return;
    seen.add(value);
    for (const [k, v] of Object.entries(value)) { checkText(k, `a name in ${where}`, seen); checkText(v, `${where}.${k}`, seen); }
}

// checkManifest looks at what the pages and the paths are made from. The rules
// of the format are the agent's, see inspect-plugin.
function checkManifest(m, id, version) {
    if (typeof m !== "object" || m === null) throw new Error("plugin.yaml is not a manifest");
    if (m.id !== id || m.version !== version) throw new Error("plugin.yaml has another id or version than the registry");
    checkText({ ...m, config: undefined }, "plugin.yaml");
    for (const [what, value, max] of [["name", m.name, 60], ["author.name", m.author?.name, 60], ["license", m.license, 60], ["description", m.description, 4000]]) {
        if (typeof value !== "string" || !value.trim() || value.length > max) throw new Error(`${what} must be a text of 1 to ${max} characters`);
    }
    if (/^\W*platypus\W*$/i.test(m.author.name)) throw new Error("author.name must be yours, not Platypus");
    const file = (what, name, end) => {
        if (typeof name !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(name) || !name.endsWith(end)) throw new Error(`${what} must be a plain file name that ends with ${end}`);
    };
    file("runtime.entry", m.runtime?.entry, ".wasm");
    file("signature.sig_file", m.signature?.sig_file, ".minisig");
    const os = m.runtime.os_targets;
    if (!Array.isArray(os) || !os.length || !os.every((o) => ["linux", "darwin", "windows"].includes(o))) throw new Error("runtime.os_targets must say which of linux, darwin and windows the plugin is for");
}

// fetchPackage gets one version. The sha256 of all three files was reviewed,
// so it does not matter who serves them: the website has its own copy, which
// stays when the author's is gone.
async function fetchPackage(entry, v, { root, get }) {
    const dir = path.join(root, entry.id, v.version);
    const one = async (what, name) => {
        const { url, sha256: want } = v[what];
        const file = path.join(dir, name);
        if (existsSync(file) && sha256(readFileSync(file)) === want) return readFileSync(file);
        const failed = [];
        for (const from of [`${SITE}/plugins/${entry.id}/${v.version}/${name}`, url].filter(Boolean)) {
            try {
                const bytes = await get(from, { limit: LIMITS[what] });
                const is = sha256(bytes);
                if (is === want) return bytes;
                failed.push(`${from} has the sha256 ${is}, it must be ${want}`);
            } catch (e) { failed.push(`${from}: ${e.message}`); }
        }
        throw new Error(`${what}: ${failed.at(-1)}`);
    };
    const manifest = await one("manifest", "plugin.yaml");
    const m = load(manifest.toString("utf8"));
    checkManifest(m, entry.id, v.version);
    const files = [["plugin.yaml", manifest], [m.runtime.entry, await one("wasm", m.runtime.entry)], [m.signature.sig_file, await one("signature", m.signature.sig_file)]];
    rmSync(dir, { recursive: true, force: true });
    mkdirSync(dir, { recursive: true });
    for (const [name, bytes] of files) writeFileSync(path.join(dir, name), bytes);
    const bundle = readBundle(dir);
    try { return { ...bundle, checked: verify(bundle, pubFile(root, entry.id)) }; } catch (e) { rmSync(dir, { recursive: true, force: true }); throw e; }
}

export const pubFile = (root, id) => path.join(root, `${id}.pub`);

// fetchAll returns the packages of every entry, newest version first, and
// removes from `root` what is not listed any more.
export async function fetchAll(entries, { root = FETCHED, get = download } = {}) {
    const packages = new Map(), wrong = [];
    mkdirSync(root, { recursive: true });
    const names = new Set(entries.flatMap((e) => [e.id, `${e.id}.pub`]));
    for (const name of readdirSync(root)) if (!names.has(name)) rmSync(path.join(root, name), { recursive: true });
    for (const entry of entries) {
        writeFileSync(pubFile(root, entry.id), `untrusted comment: minisign public key ${keyIDs(entry.public_key)[0]}\n${entry.public_key}\n`);
        const dir = path.join(root, entry.id);
        const listed = new Set(entry.versions.map((v) => v.version));
        if (existsSync(dir)) for (const name of readdirSync(dir)) if (!listed.has(name)) rmSync(path.join(dir, name), { recursive: true });
        const mine = [];
        for (const v of [...entry.versions].sort((a, b) => byVersion(b.version, a.version))) {
            try { mine.push(await fetchPackage(entry, v, { root, get })); } catch (e) { wrong.push(`${entry.id} ${v.version}: ${e.message.replace(`${entry.id} ${v.version}: `, "")}`); }
        }
        packages.set(entry.id, mine);
    }
    return { packages, wrong };
}
