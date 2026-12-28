// Tests of the registry with packages made and signed here, by keys that last
// as long as the test. The last test asks the agent's own code, so it needs Go.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash, generateKeyPairSync, randomBytes, sign } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import https from "node:https";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { dump } from "js-yaml";
import { SITE } from "../site.config.ts";
import { directoryIsOpen } from "../src/lib/data.ts";
import { builtinNames } from "../src/lib/permissions.ts";
import { must } from "../src/lib/util.ts";
import { alike, askAgent, compare, disagreement, disguises, keyInRepository, report, sameEnd } from "./check-registry.ts";
import { type Options, download, isPublic } from "./download.ts";
import { EMBEDDED, verify, verifyIndex } from "./plugins.ts";
import { takePull } from "./pull.ts";
import { type Entry, FILES, fetchAll, indexed, parseEntry, pubFile, readEntries, safe } from "./registry.ts";

const tmp = mkdtempSync(path.join(tmpdir(), "platypus-registry-"));
after(() => rmSync(tmp, { recursive: true, force: true }));
const sha256 = (b: Buffer) => createHash("sha256").update(b).digest("hex");
const ID = "io.github.anna.disk";
const WASM = Buffer.from([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0]); // an empty module

function publisher() {
    const { publicKey, privateKey } = generateKeyPairSync("ed25519"), id = randomBytes(8);
    const b64 = (...parts: Buffer[]) => Buffer.concat(parts).toString("base64");
    return {
        id: id.toString("hex"),
        line: b64(Buffer.from("Ed"), id, publicKey.export({ format: "der", type: "spki" }).subarray(-32)),
        sign(wasm: Buffer, comment: string) {
            const sig = sign(null, wasm, privateKey);
            return Buffer.from(`untrusted comment: test\n${b64(Buffer.from("Ed"), id, sig)}\ntrusted comment: ${comment}\n${b64(sign(null, Buffer.concat([sig, Buffer.from(comment)]), privateKey))}\n`);
        },
    };
}

const key = publisher();

// submission returns an entry and the files it names, by address.
const covers = (manifest: Buffer, version: string) => `platypus-plugin:1 ${ID}@${version} manifest-sha256:${sha256(manifest)}`;
interface Submission { entry: Entry; web: Map<string, Buffer> }
interface Change { change?: object; version?: string; wasm?: Buffer | undefined; by?: typeof key; more?: Submission[]; comment?: typeof covers }
function submission({ change = {}, version = "1.0.0", wasm = WASM, by = key, more = [], comment = covers }: Change = {}): Submission {
    const manifest = Buffer.from(dump({
        api_version: 1, id: ID, name: "Disk", version, author: { name: "Example" }, license: "MIT", description: "Looks at disks.\n",
        runtime: { type: "wasm", entry: "disk.wasm", abi: "extism/1", os_targets: ["linux"] },
        rpc: [{ name: "look", request: { proto: "A" }, response: { proto: "B" } }],
        capabilities: { "fs.read": { paths: ["/proc/mounts"] } },
        resources: { max_memory_mb: 16, max_invocation_ms: 1000 },
        signature: { algo: "minisign-ed25519", key_id: by.id, sig_file: "disk.wasm.minisig" }, ...change,
    }));
    const files = { manifest, wasm, signature: by.sign(wasm, comment(manifest, version)) }, at = (name: string) => `https://example.com/${version}/${name}`;
    const file = (name: keyof typeof files) => ({ url: at(name), sha256: sha256(files[name]) });
    const v = { version, manifest: file("manifest"), wasm: file("wasm"), signature: file("signature") };
    return {
        entry: { id: ID, category: "look", repository: "https://github.com/anna/disk", public_key: by.line, versions: [v, ...more.flatMap((s) => s.entry.versions)] },
        web: new Map([...FILES.map((name): [string, Buffer] => [at(name), files[name]]), ...more.flatMap((s) => [...s.web])]),
    };
}

let n = 0;
async function fetched({ entry, web }: Submission, root = path.join(tmp, `root${n++}`)) {
    const asked: string[] = [];
    const get = async (url: string) => { asked.push(url); const file = web.get(url); if (!file) throw new Error("the server answered 404"); return file; };
    const { packages, wrong } = await fetchAll([entry], { root, get });
    return { packages: packages.get(ID) ?? [], wrong, asked, root };
}
const refuses = async (options: Change, why: RegExp) => {
    const { packages, wrong, root } = await fetched(submission(options));
    assert.equal(packages.length, 0);
    assert.match(wrong.join(), why);
    assert.deepEqual(readdirSync(root).filter((f) => f !== `${ID}.pub` && readdirSync(path.join(root, f)).length), []);
};

test("a signed package is fetched, checked and kept", async () => {
    const s = submission(), first = await fetched(s);
    assert.deepEqual(first.wrong, []);
    assert.equal(first.packages[0]?.checked.wasmSHA256, sha256(WASM));
    const again = await fetched({ ...s, web: new Map() }, first.root);
    assert.deepEqual([again.wrong, again.asked], [[], []]);
});

test("the website's own copy comes first, the author's is the fallback", async () => {
    const { asked } = await fetched(submission());
    assert.match(asked[0] ?? "", /\/plugins\/io\.github\.anna\.disk\/1\.0\.0\/plugin\.yaml$/);
    assert.equal(asked[1], "https://example.com/1.0.0/manifest");
});

test("what is not listed any more goes", async () => {
    const { root } = await fetched(submission({ version: "1.1.0", more: [submission()] }));
    assert.deepEqual(readdirSync(path.join(root, ID)).sort(), ["1.0.0", "1.1.0"]);
    await fetched(submission({ version: "1.1.0" }), root);
    assert.deepEqual(readdirSync(path.join(root, ID)), ["1.1.0"]);
});

test("a file with another sha256 is refused", async () => {
    for (const what of ["manifest", "wasm", "signature"]) {
        const s = submission();
        s.web.set(`https://example.com/1.0.0/${what}`, Buffer.from("something else"));
        const { packages, wrong } = await fetched(s);
        assert.equal(packages.length, 0);
        assert.match(wrong.join(), new RegExp(`${what}: .*it must be`));
    }
});

test("a signature by another key, or over another wasm, is refused", async () => {
    const forged = (sig: Buffer) => { const s = submission(); s.web.set("https://example.com/1.0.0/signature", sig); for (const v of s.entry.versions) v.signature.sha256 = sha256(sig); return fetched(s); };
    assert.match((await forged(publisher().sign(WASM, "x"))).wrong.join(), /another key/);
    assert.match((await forged(key.sign(Buffer.from("other"), "x"))).wrong.join(), /does not match the wasm/);
    assert.match((await forged(Buffer.from("nothing"))).wrong.join(), /not a minisign signature/);
    await refuses({ change: { signature: { key_id: "0011223344556677", sig_file: "disk.wasm.minisig" } } }, /names another key/);
});

test("a signature that does not cover plugin.yaml is refused", async () => {
    await refuses({ comment: () => `${ID}@1.0.0` }, /does not cover plugin.yaml/);
    await refuses({ comment: (m, v) => covers(m, v).replace(":1 ", ":2 ") }, /for another plugin.yaml/);
    await refuses({ comment: (m) => covers(m, "0.9.0") }, /for another plugin.yaml/);
    await refuses({ comment: (m, v) => covers(Buffer.concat([m, Buffer.from("\n")]), v) }, /for another plugin.yaml/);
});

test("names from the manifest cannot leave the folder", async () => {
    for (const entry of ["../../x.wasm", "/etc/x.wasm", "a/b.wasm", ".wasm", "x.wasm\n", "plugin.yaml"]) await refuses({ change: { runtime: { entry, os_targets: ["linux"] } } }, /plain file name|invisible/);
    await refuses({ change: { signature: { key_id: key.id, sig_file: "../x.minisig" } } }, /plain file name/);
});

test("the manifest must be the one of the entry, and readable", async () => {
    await refuses({ change: { id: "io.github.anna.other" } }, /another id/);
    await refuses({ change: { version: "9.9.9" } }, /another id or version/);
    await refuses({ change: { name: "Disk\u202egnp" } }, /invisible/);
    await refuses({ change: { name: "x".repeat(61) } }, /1 to 60/);
    await refuses({ change: { author: { name: " Platypus" } } }, /must be yours/);
    await refuses({ change: { runtime: { entry: "disk.wasm" } } }, /os_targets/);
    const paths = ["/a"]; // dump writes the second one as an alias
    await refuses({ change: { capabilities: { "fs.read": { paths }, "fs.write": { paths } } } }, /YAML alias/);
});

test("entries follow the schema and the rules", () => {
    const { entry } = submission(), first = must(entry.versions[0], "a version");
    const parse = (change: object, name = `${ID}.yaml`) => () => parseEntry(name, dump({ ...entry, ...change }));
    assert.equal(parse({})().id, ID);
    const file = (url: string) => ({ versions: [{ ...first, wasm: { ...first.wasm, url } }] });
    for (const url of ["http://example.com/a", "file:///etc/passwd", "https://user:pw@example.com/a", "https://[::1]/a", "https://example.com/a b"]) assert.throws(parse(file(url)), /url/);
    assert.throws(parse({}, "io.github.anna.other.yaml"), /must be named/);
    assert.throws(parse({ id: "../x" }, "../x.yaml"), /id/);
    assert.throws(parse({ id: "com.platypus.sys-info" }, "com.platypus.sys-info.yaml"), /id/);
    assert.throws(parse({ description: "trust me" }), /additional properties/);
    for (const repository of ["javascript:alert(1)", "https://github.com/anna/..", "https://github.com/anna/a/b"]) assert.throws(parse({ repository }), /repository/);
    assert.throws(parse({ versions: [first, first] }), /listed twice/);
    assert.throws(parse({ id: "com.example.disk" }, "com.example.disk.yaml"), /id/);
    assert.throws(parse({ repository: "https://github.com/bob/disk" }), /GitHub account anna/);
    assert.throws(parse({ repository: "https://github.com/anna" }), /repository/);
    assert.equal(parse({ repository: "https://github.com/Anna/disk" })().id, ID);
    const bad = [{ version: "1.0.0", reason: "sends data away" }];
    assert.equal(parse({ versions: [], withdrawn: bad })().withdrawn?.length, 1);
    assert.throws(parse({ withdrawn: bad }), /listed twice/);
    assert.throws(parse({ versions: [] }), /no version/);
    assert.throws(parse({ versions: [], withdrawn: [{ version: "1.0.0" }] }), /reason/);
    assert.throws(parse({ versions: [], withdrawn: [{ version: "1.0.0", reason: "a\u202eb" }] }), /invisible/);
});

test("nobody takes a key id that is in use, and no file is a link", () => {
    const dir = mkdtempSync(path.join(tmp, "entries"));
    const write = (id: string, public_key: string) => writeFileSync(path.join(dir, `${id}.yaml`), dump({ ...submission().entry, id, public_key }));
    const raw = Buffer.from(key.line, "base64");
    const other = Buffer.from(publisher().line, "base64");
    write("io.github.anna.a", key.line);
    write("io.github.anna.b", key.line);
    write("io.github.anna.c", Buffer.concat([raw.subarray(0, 10), other.subarray(10)]).toString("base64"));
    write("io.github.anna.d", readFileSync(path.join(EMBEDDED, "publisher.pub"), "utf8").split("\n")[1] ?? "");
    symlinkSync("/etc/passwd", path.join(dir, "io.github.anna.e.yaml"));
    const { entries, wrong } = readEntries(dir);
    assert.deepEqual(entries.map((e) => e.id), ["io.github.anna.a", "io.github.anna.b"]);
    assert.match(wrong[0] ?? "", /c\.yaml: the key id .* belongs to io\.github\.anna\.a/);
    assert.match(wrong[1] ?? "", /d\.yaml: .* belongs to Platypus itself/);
    assert.match(wrong[2] ?? "", /e\.yaml: not a file/);
});

test("the report says what is new", async () => {
    const more = { "fs.read": { paths: ["/proc/mounts", "/"] }, exec: { commands: ["/bin/s\u04bb", "*"] } };
    const { packages } = await fetched(submission({ version: "1.1.0", change: { capabilities: more }, more: [submission()] }));
    const p = must(packages[0], "the new version"), before = must(packages[1], "the old version");
    const text = report(p, before);
    for (const line of ["HIGH RISK: Execute commands", "- /bin/s\\u{4bb}", "+ NEW PERMISSION: Execute commands", "+ Filesystem read: /", "The code is that of 1.0.0", '! "Execute commands" has no limit: *', '! "Filesystem read" has no limit: /']) assert.ok(text.includes(line), `${line}\n${text}`);
    assert.ok(report(before).includes("MEDIUM RISK: Filesystem read"));
    assert.ok(text.includes(`key ${key.id}`));
});

test("a reviewed version does not change", () => {
    const old = submission().entry, next = submission({ version: "1.1.0", more: [submission()] }).entry;
    assert.deepEqual(compare(next, old), { fresh: ["1.1.0"], wrong: [], notes: [] });
    assert.match(compare(submission({ change: { name: "Other" } }).entry, old).wrong.join(), /needs a new version/);
    assert.match(compare(submission({ by: publisher() }).entry, old).notes.join(), /KEY HAS CHANGED/);
    assert.match(compare(submission({ version: "1.1.0" }).entry, old).notes.join(), /1\.0\.0 is not listed/);
    const gone = { ...next, versions: next.versions.slice(0, 1), withdrawn: [{ version: "1.0.0", reason: "sends data away" }] };
    assert.deepEqual(compare(gone, next), { fresh: [], wrong: [], notes: ["WITHDRAWN: 1.0.0: sends data away"] });
    assert.match(compare(next, gone).wrong.join(), /has to stay in/);
});

test("the key must be in the repository of the account", async () => {
    const { entry } = submission(), asked: string[] = [];
    const answer = (text: string) => (url: string) => { asked.push(url); return Promise.resolve(Buffer.from(text)); };
    assert.equal(await keyInRepository(entry, answer(`untrusted comment: x\r\n${key.line}\r\n`)), undefined);
    assert.equal(asked[0], "https://raw.githubusercontent.com/anna/disk/HEAD/platypus-plugin.pub");
    assert.match(await keyInRepository(entry, answer(publisher().line)) ?? "", /another key/);
    assert.match(await keyInRepository(entry, () => Promise.reject(new Error("the server answered 404"))) ?? "", /must have the key.*404/);
});

test("a name that looks like another plugin's is reported", () => {
    const p = (id: string, name: string) => ({ id, manifest: { name } }), mine = p(ID, "Disk usage");
    const all = [mine, p("com.platypus.sys-disk-linux", "Disk Usage (linux)"), p("io.github.bob.disk", "Disk-usage"), p("io.github.bob.net", "Network")];
    assert.deepEqual(alike(mine, all), ["com.platypus.sys-disk-linux", "io.github.bob.disk"]);
});

test("a last part of an id that people can mistake is reported", () => {
    const to = (...ids: string[]) => sameEnd({ id: ID }, [ID, ...ids].map((id) => ({ id })));
    assert.deepEqual(to("io.github.bob.net", "io.github.bob.disks"), []); // too short to compare by a letter
    assert.match(to("io.github.bob.disk").join(), /^io\.github\.bob\.disk ends with the same name, "disk"/);
    assert.equal(to("com.platypus.sys-disk-linux", "com.platypus.sys-disk-darwin").length, 1);
    const near = (id: string) => sameEnd({ id: "io.github.anna.fail2ban" }, [{ id }]).length;
    assert.deepEqual(["fail2bann", "fail2bam", "fai2ban", "failban2", "docker"].map((x) => near(`io.github.bob.${x}`)), [1, 1, 1, 0, 0]);
});

test("a plugin can bring its Chinese", async () => {
    const change = { translations: { zh: { name: "磁盘用量", description: "查看磁盘。\n每行一条。\n" } } };
    const { packages: [p], wrong } = await fetched(submission({ change }));
    assert.deepEqual(wrong, []);
    const said = report(must(p, "the package"));
    assert.match(said, /name +Disk\n +in Chinese 磁盘用量\n/);
    assert.match(said, /\| Looks at disks\.\n[^|]*\| 查看磁盘。\n +\| 每行一条。\n/);
    assert.deepEqual(alike(must(p, "the package"), builtinNames), ["com.platypus.sys-disk"]);
    for (const [zh, why] of [[{}, /needs a name or/], [{ name: " " }, /1 to 60/], [{ name: "a".repeat(61) }, /1 to 60/], [{ description: 3 }, /1 to 4000/], [{ name: "a\u202eb" }, /invisible/], [{ name: "a\nb" }, /invisible/]] as const) {
        await refuses({ change: { translations: { zh } } }, why);
    }
    await refuses({ change: { translations: { zh: { name: "a" }, de: { name: "b" } } } }, /can only have zh/);
});

test("names that imitate are reported", () => {
    assert.deepEqual(alike({ id: ID, manifest: { name: "\u78c1\u76d8\u7528\u91cf" } }, builtinNames), ["com.platypus.sys-disk"]);
    const says = (name: string, by = "Anna") => disguises({ manifest: { name, author: { name: by } } }).join();
    assert.equal(says("Disk 2 \u78c1\u76d8"), "");
    assert.match(says("D\u0456sk"), /name has letters.*D\\u\{456\}sk/);
    assert.match(says("Disk", "The Platypus team"), /publisher has "Platypus"/);
});

test("a pull request is read without checking it out", () => {
    const repo = mkdtempSync(path.join(tmp, "repo")), git = (...args: string[]) => execFileSync("git", ["-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args], { encoding: "utf8", stdio: "pipe" }).trim();
    const write = (file: string, text: string) => { mkdirSync(path.dirname(path.join(repo, file)), { recursive: true }); writeFileSync(path.join(repo, file), text); };
    const commit = () => { git("add", "."); git("commit", "-qm", "x"); return git("rev-parse", "HEAD"); };
    git("init", "-qb", "main");
    git("remote", "add", "origin", repo);
    write("website/registry/a.yaml", "old");
    commit();
    git("checkout", "-qb", "one");
    write("website/registry/b.yaml", "new");
    git("update-ref", "refs/pull/1/head", commit());
    write("website/scripts/check.ts", "evil");
    git("update-ref", "refs/pull/2/head", commit());
    git("checkout", "-q", "main");
    write("website/registry/c.yaml", "came later");
    const main = commit(), one = takePull("1", repo), two = takePull("2", repo);
    assert.deepEqual([one.base, one.head, one.wrong], [main, git("rev-parse", "refs/pull/1/head"), []]);
    assert.deepEqual(readdirSync(one.entries).sort(), ["a.yaml", "b.yaml", "c.yaml"]);
    assert.match(two.wrong.join(), /outside the entries.*website\/scripts\/check\.ts/);
    assert.throws(() => takePull("--upload-pack=x", repo), /say the number/);
    for (const { dir } of [one, two]) rmSync(dir, { recursive: true });
});

test("the site takes only a signed index, and opens with its release", () => {
    const pub = path.join(tmp, "index.pub"), index = Buffer.from('{"plugins": []}\n');
    writeFileSync(pub, `untrusted comment: x\n${key.line}\n`);
    const signed = (comment: string) => key.sign(index, comment).toString();
    verifyIndex(index, signed("platypus-index:1"), pub);
    assert.throws(() => verifyIndex(Buffer.from("{}"), signed("platypus-index:1"), pub), /does not match the index/);
    assert.throws(() => verifyIndex(index, signed("platypus-plugin:1"), pub), /not one of an index/);
    assert.throws(() => verifyIndex(index, signed("platypus-index:1")), /another key/);
    assert.deepEqual(["v2.9.0", "v2.9.10", "v2.10.0", "v3.0.0"].map(directoryIsOpen), [false, false, true, true]);
});

test("no text of a publisher goes into HTML", () => {
    for (const lang of ["en", "zh"]) for (const line of readFileSync(`src/i18n/plugins.${lang}.yaml`, "utf8").split("\n")) assert.doesNotMatch(line, /<.*\{(author|title)\}|\{(author|title)\}.*</);
});

test("the build takes the packages of the signed index", async () => {
    const both = submission({ version: "1.1.0", more: [submission()] }), old = must(both.entry.versions[1], "version 1.0.0");
    const index = { plugins: [{
        plugin_id: ID, version: "1.0.0", tags: ["look"], repository: both.entry.repository, publisher_pubkey_b64: Buffer.from(`untrusted comment: x\n${key.line}\n`).toString("base64"),
        manifest_sha256_hex: old.manifest.sha256, wasm_sha256_hex: old.wasm.sha256, signature_sha256_hex: old.signature.sha256,
    }] };
    const listed = (entries: Entry[]) => must(indexed(index, entries)[0], "the plugin of the index");
    // Merged, but not signed yet: 1.1.0 waits.
    const { packages, wrong } = await fetched({ entry: listed([both.entry]), web: both.web });
    assert.deepEqual([wrong, packages.map((p) => p.version)], [[], ["1.0.0"]]);
    // Withdrawn, but not signed yet: the site still has its own copy.
    const names = { manifest: "plugin.yaml", wasm: "disk.wasm", signature: "disk.wasm.minisig" };
    const own = new Map(FILES.map((what) => [`${SITE}/plugins/${ID}/1.0.0/${names[what]}`, must(both.web.get(`https://example.com/1.0.0/${what}`), what)]));
    assert.deepEqual((await fetched({ entry: listed([]), web: own })).wrong, []);
});

test("text of a submission is no command of the log", () => {
    assert.equal(safe("a\n::error::b\u001b[31m ##[group]"), "a\\u{a}::error::b\\u{1b}[31m ## [group]");
});

test("only public addresses", () => {
    for (const ip of ["127.0.0.1", "10.1.2.3", "169.254.169.254", "172.31.0.1", "192.168.1.1", "100.64.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255", "::1", "::", "fe80::1", "fd00::1", "::ffff:127.0.0.1", "::ffff:7f00:1", "64:ff9b::7f00:1", "2002:7f00:1::", "nonsense"]) assert.equal(isPublic(ip), false, ip);
    for (const ip of ["140.82.121.3", "185.199.108.153", "2606:50c0:8000::153"]) assert.equal(isPublic(ip), true, ip);
});

let server: https.Server, tls: { ca: Buffer };
before(async () => {
    const k = path.join(tmp, "key.pem"), c = path.join(tmp, "cert.pem");
    execFileSync("openssl", ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost", "-keyout", k, "-out", c], { stdio: "ignore" });
    tls = { ca: readFileSync(c) };
    server = https.createServer({ key: readFileSync(k), cert: tls.ca }, (req, res) => {
        const to = new Map([["/loop", "/loop"], ["/http", "http://localhost/"], ["/number", "https://127.0.0.1/"], ["/moved", "/file"]]).get(req.url ?? "");
        if (to) return res.writeHead(302, { location: to }).end();
        if (req.url === "/file") return res.end("hello");
        if (req.url === "/slow") return res.write("a");
        res.writeHead(404).end();
    });
    await new Promise<void>((r) => server.listen(0, "localhost", r));
});
after(() => { server.closeAllConnections(); server.close(); });

test("downloads have limits", async () => {
    const address = server.address(), port = typeof address === "object" ? address?.port : undefined;
    const at = (p: string, more: Partial<Options> = {}) => download(`https://localhost:${port}${p}`, { limit: 100, allowed: () => true, tls, ...more });
    assert.equal(String(await at("/file")), "hello");
    assert.equal(String(await at("/moved")), "hello");
    await assert.rejects(at("/file", { limit: 4 }), /larger than 4/);
    await assert.rejects(at("/slow", { seconds: 0.2 }), /longer than/);
    await assert.rejects(at("/loop"), /too many redirects/);
    await assert.rejects(at("/http"), /not https/);
    await assert.rejects(at("/number"), /is a number/);
    await assert.rejects(at("/none"), /404/);
    await assert.rejects(at("/file", { allowed: undefined }), /not a public address/);
});

test("the agent's own code agrees", { timeout: 300_000 }, async () => {
    const answerOf = (pub: string, dir: string) => must(askAgent(pub, [dir])[0], "the answer of the agent");
    const ask = async (change: object, wasm?: Buffer) => {
        const { packages: [p], wrong, root } = await fetched(submission({ change, wasm }));
        assert.deepEqual(wrong, []);
        return p && disagreement(p, answerOf(pubFile(root, ID), p.dir));
    };
    // The same change of plugin.yaml, refused by both.
    const { packages, root } = await fetched(submission()), p = must(packages[0], "the package"), file = path.join(p.dir, "plugin.yaml");
    writeFileSync(file, readFileSync(file, "utf8").replace("/proc/mounts", "/"));
    assert.throws(() => verify(p, pubFile(root, ID)), /for another plugin.yaml/);
    assert.match(disagreement(p, answerOf(pubFile(root, ID), p.dir)) ?? "", /for another plugin.yaml/);
    assert.equal(await ask({}), undefined);
    assert.equal(await ask({ translations: { zh: { name: "磁盘" } } }), undefined);
    assert.match((await ask({ capabilities: { "fs.read": { paths: ["relative"] } } })) ?? "", /an agent refuses it: .*absolute path/);
    assert.match((await ask({ capabilities: { fs_read: { paths: ["/etc"] } } })) ?? "", /reads plugin.yaml differently/);
    // The line of a fixed command is written twice, here and in Go.
    const commands = [
        { name: "a", program: ["/usr/bin/psql", "/opt/a b/psql"], args: ["-c", "SELECT 'x'", "it's $x", ""], user: "postgres", timeout_seconds: 8, max_output_kb: 1 },
        { name: "b", program: ["/usr/bin/id"], timeout_seconds: 1, max_output_kb: 1 },
    ];
    assert.equal(await ask({ capabilities: { commands }, requires_features: ["fixed_commands"] }), undefined);
    assert.match((await ask({ requires_features: ["telepathy"] })) ?? "", /telepathy/);
    assert.match((await ask({}, Buffer.from("not wasm"))) ?? "", /not a wasm module/);
});
