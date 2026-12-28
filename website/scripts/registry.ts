// Gets the packages of the registry or of the signed index into .registry/,
// checked. The site takes the index, so what is merged appears once the owner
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
import { SITE } from "../site.config.ts";
import schema from "../registry/schema.json" with { type: "json" };
import { type PluginIndex, REPO } from "../src/lib/data.ts";
import { inside, must, reason } from "../src/lib/util.ts";
import { download } from "./download.ts";
import { type Bundle, EMBEDDED, byVersion, keyIDs, readBundle, verify } from "./plugins.ts";

/** A file of a version, by the name of its part. */
export const FILES = ["manifest", "wasm", "signature"] as const;
type File = (typeof FILES)[number];
interface EntryVersion extends Record<File, { url: string | undefined; sha256: string }> { version: string }
/** What schema.json describes. */
export interface Entry { id: string; category: string; repository: string; public_key: string; versions: EntryVersion[]; withdrawn?: { version: string; reason: string }[] }
/** A package that was compared with its entry, and what verify found. */
export interface CheckedBundle extends Bundle { checked: ReturnType<typeof verify> }
/** Gets a file; the tests have their own. */
export type Get = (url: string, options: { limit: number }) => Promise<Buffer>;

export const ENTRIES = path.join(REPO, "website/registry");
export const FETCHED = path.join(REPO, "website/.registry");

// safe makes a stranger's text harmless in a log and a terminal: one line, no
// control or invisible characters, no command of the CI (those that start a
// line are prevented by starting every line with a text of ours). With `ascii`,
// letters that only look like others show up as well.
export const safe = (text: unknown, ascii = false) => String(text)
    .replace(ascii ? /[^ -~]/gu : /[\p{C}\p{Zl}\p{Zp}]/gu, (c) => `\\u{${c.codePointAt(0)?.toString(16)}}`)
    .replaceAll("##[", "## [");

// What an agent takes, internal/pluginbundle/package.go. It takes a wasm
// of 64 MiB, but Cloudflare serves no file above 25.
const LIMITS: Record<File, number> = { manifest: 1 << 20, wasm: 20 << 20, signature: 8 << 10 };

const sha256 = (bytes: Buffer) => createHash("sha256").update(bytes).digest("hex");
const validate = new Ajv({ allErrors: true }).compile<Entry>(schema);

export function parseEntry(name: string, text: string): Entry {
    if (text.length > 1 << 16) throw new Error("the file is larger than 64 KiB");
    const entry = load(text);
    if (!validate(entry)) throw new Error((validate.errors ?? []).map((e) => `${e.instancePath || "the file"} ${e.message}`).join("; "));
    if (name !== `${entry.id}.yaml`) throw new Error(`the file must be named ${entry.id}.yaml`);
    const account = entry.id.split(".")[2];
    if (entry.repository.split("/")[3]?.toLowerCase() !== account) throw new Error(`the repository must be one of the GitHub account ${account}, which is in the id`);
    const versions = [...entry.versions, ...(entry.withdrawn ?? [])].map((v) => v.version);
    if (!versions.length) throw new Error("it has no version");
    if (new Set(versions).size !== versions.length) throw new Error("a version is listed twice");
    for (const w of entry.withdrawn ?? []) checkText(w.reason, "reason");
    return entry;
}

// readEntries returns { entries, wrong }: one bad file does not hide the others.
export function readEntries(dir = ENTRIES) {
    const entries: Entry[] = [], wrong: string[] = [], owners = new Map<string, { key: string; who: string }>();
    const system = must(readFileSync(path.join(EMBEDDED, "publisher.pub"), "utf8").split("\n")[1], "the key in publisher.pub");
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
        } catch (e) { wrong.push(`${name}: ${reason(e)}`); }
    }
    return { entries, wrong };
}

// indexed returns what the index lists in the form of registry entries. The
// address at the author is known while the registry has the version.
export function indexed(index: PluginIndex, entries: Entry[]): Entry[] {
    return [...Map.groupBy(index.plugins, (p) => p.plugin_id)].map(([id, plugins]) => {
        const one = must(plugins[0], `a version of ${id}`);
        return {
            id, category: must(one.tags[0], `the category of ${id}`), repository: one.repository,
            public_key: must(Buffer.from(one.publisher_pubkey_b64, "base64").toString("utf8").split("\n")[1], `the key of ${id}`),
            versions: plugins.map((p) => {
                const known = entries.find((e) => e.id === id)?.versions.find((v) => v.version === p.version);
                const file = (what: File) => ({ sha256: p[`${what}_sha256_hex`], url: known?.[what].url });
                return { version: p.version, manifest: file("manifest"), wasm: file("wasm"), signature: file("signature") };
            }),
        };
    });
}

// Text that shows as something else than it is: control characters and the
// invisible ones that turn the direction of writing.
const hidden = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u;
function checkText(value: unknown, where: string, seen = new Set<unknown>()) {
    if (typeof value === "string" && hidden.test(where.endsWith("description") ? value.replace(/[\n\t]/g, " ") : value)) throw new Error(`${where} has invisible characters`);
    if (typeof value !== "object" || value === null) return;
    // A few aliases can stand for billions of values.
    if (seen.has(value)) throw new Error(`${where} is a YAML alias: write it out`);
    seen.add(value);
    for (const [k, v] of Object.entries(value)) { checkText(k, `a name in ${where}`, seen); checkText(v, `${where}.${k}`, seen); }
}

// The site and the web UI have two languages. The English texts stay the ones
// that always exist, so a translation may have one of the two.
function checkTranslations(all: unknown, text: (what: string, value: unknown, max: number) => string) {
    if (all === undefined) return;
    if (typeof all !== "object" || all === null || Object.keys(all).join() !== "zh") throw new Error("translations can only have zh");
    const zh = inside(all, "zh"), name = inside(zh, "name"), description = inside(zh, "description");
    if (name === undefined && description === undefined) throw new Error("translations.zh needs a name or a description");
    if (name !== undefined) text("translations.zh.name", name, 60);
    if (description !== undefined) text("translations.zh.description", description, 4000);
}

// checkManifest looks at what the pages and the paths are made from. The rules
// of the format are the agent's, see inspect-plugin.
// It returns the names of the other two files.
function checkManifest(m: unknown, id: string, version: string) {
    if (typeof m !== "object" || m === null) throw new Error("plugin.yaml is not a manifest");
    if (inside(m, "id") !== id || inside(m, "version") !== version) throw new Error("plugin.yaml has another id or version than the registry");
    checkText({ ...m, config: undefined }, "plugin.yaml");
    const text = (what: string, value: unknown, max: number) => {
        if (typeof value !== "string" || !value.trim() || value.length > max) throw new Error(`${what} must be a text of 1 to ${max} characters`);
        return value;
    };
    text("name", inside(m, "name"), 60);
    const author = text("author.name", inside(inside(m, "author"), "name"), 60);
    text("license", inside(m, "license"), 60);
    text("description", inside(m, "description"), 4000);
    checkTranslations(inside(m, "translations"), text);
    if (/^\W*platypus\W*$/i.test(author)) throw new Error("author.name must be yours, not Platypus");
    const file = (what: string, name: unknown, end: string) => {
        if (typeof name !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(name) || !name.endsWith(end)) throw new Error(`${what} must be a plain file name that ends with ${end}`);
        return name;
    };
    const runtime = inside(m, "runtime"), os = inside(runtime, "os_targets");
    const wasm = file("runtime.entry", inside(runtime, "entry"), ".wasm");
    const signature = file("signature.sig_file", inside(inside(m, "signature"), "sig_file"), ".minisig");
    if (!Array.isArray(os) || !os.length || !os.every((o) => ["linux", "darwin", "windows"].includes(o))) throw new Error("runtime.os_targets must say which of linux, darwin and windows the plugin is for");
    return { wasm, signature };
}

// fetchPackage gets one version. The sha256 of all three files was reviewed,
// so it does not matter who serves them: the website has its own copy, which
// stays when the author's is gone.
async function fetchPackage(entry: Entry, v: EntryVersion, { root, get }: { root: string; get: Get }): Promise<CheckedBundle> {
    const dir = path.join(root, entry.id, v.version);
    const one = async (what: File, name: string) => {
        const { url, sha256: want } = v[what];
        const file = path.join(dir, name);
        if (existsSync(file) && sha256(readFileSync(file)) === want) return readFileSync(file);
        const failed: string[] = [];
        for (const from of [`${SITE}/plugins/${entry.id}/${v.version}/${name}`, url].filter((u) => u !== undefined)) {
            try {
                const bytes = await get(from, { limit: LIMITS[what] });
                const is = sha256(bytes);
                if (is === want) return bytes;
                failed.push(`${from} has the sha256 ${is}, it must be ${want}`);
            } catch (e) { failed.push(`${from}: ${reason(e)}`); }
        }
        throw new Error(`${what}: ${failed.at(-1)}`);
    };
    const manifest = await one("manifest", "plugin.yaml");
    const names = checkManifest(load(manifest.toString("utf8")), entry.id, v.version);
    const files = [{ name: "plugin.yaml", bytes: manifest }, { name: names.wasm, bytes: await one("wasm", names.wasm) }, { name: names.signature, bytes: await one("signature", names.signature) }];
    rmSync(dir, { recursive: true, force: true });
    mkdirSync(dir, { recursive: true });
    for (const { name, bytes } of files) writeFileSync(path.join(dir, name), bytes);
    try {
        const bundle = readBundle(dir);
        return { ...bundle, checked: verify(bundle, pubFile(root, entry.id)) };
    } catch (e) { rmSync(dir, { recursive: true, force: true }); throw e; }
}

export const pubFile = (root: string, id: string) => path.join(root, `${id}.pub`);

// fetchAll returns the packages of every entry, newest version first, and
// removes from `root` what is not listed any more.
export async function fetchAll(entries: Entry[], { root = FETCHED, get = download }: { root?: string; get?: Get } = {}) {
    const packages = new Map<string, CheckedBundle[]>(), wrong: string[] = [];
    mkdirSync(root, { recursive: true });
    const names = new Set(entries.flatMap((e) => [e.id, `${e.id}.pub`]));
    for (const name of readdirSync(root)) if (!names.has(name)) rmSync(path.join(root, name), { recursive: true });
    for (const entry of entries) {
        writeFileSync(pubFile(root, entry.id), `untrusted comment: minisign public key ${keyIDs(entry.public_key)[0]}\n${entry.public_key}\n`);
        const dir = path.join(root, entry.id);
        const listed = new Set(entry.versions.map((v) => v.version));
        if (existsSync(dir)) for (const name of readdirSync(dir)) if (!listed.has(name)) rmSync(path.join(dir, name), { recursive: true });
        const mine: CheckedBundle[] = [];
        for (const v of [...entry.versions].sort((a, b) => byVersion(b.version, a.version))) {
            try { mine.push(await fetchPackage(entry, v, { root, get })); } catch (e) { wrong.push(`${entry.id} ${v.version}: ${reason(e).replace(`${entry.id} ${v.version}: `, "")}`); }
        }
        packages.set(entry.id, mine);
    }
    return { packages, wrong };
}
