import assert from "node:assert/strict";
import { test } from "node:test";
import { newest, wrongFiles } from "./release.ts";

const asset = (name: string) => ({ name, size: 5, digest: `sha256:${"a".repeat(64)}` });
const names = ["platypus-server_linux_amd64", "platypus-agent_linux_amd64", "platypus-cli_linux_amd64", "checksums.txt", "checksums.txt.sig"];
const release = (tag: string, more = {}) => ({ tag_name: tag, draft: false, prerelease: false, published_at: "2026-12-19T10:34:45Z", assets: names.map(asset), ...more });

test("takes the highest final release of version 2, not a draft and not version 1", () => {
    const candidate = release("v2.1.0-rc.1", { prerelease: true });
    const r = newest([release("v2.1.0", { draft: true }), candidate, release("v1.6.0"), release("v2.0.0"), release("v2.0.0-rc.3", { prerelease: true })]);
    assert.equal(r.tag, "v2.0.0");
    assert.deepEqual(r.files[0], { name: names[0], size: 5, sha256: "a".repeat(64) });
    const tagOf = (...tags: string[]) => newest(tags.map((tag) => release(tag))).tag;
    assert.equal(tagOf("v2.0.1", "v2.1.0", "v2.0.0"), "v2.1.0", "published before the repair of an older one");
    assert.equal(tagOf("v2.9.0", "v2.10.0", "v2.9.1"), "v2.10.0");
    const first = newest([candidate, release("v1.6.0")]);
    assert.deepEqual([first.tag, first.prerelease], ["v2.1.0-rc.1", true], "while there is no final one");
});

test("refuses an answer that is no complete release", () => {
    assert.throws(() => newest({ message: "API rate limit exceeded" }));
    assert.throws(() => newest([release("v1.6.0")]));
    assert.throws(() => newest([release("v2.0.0", { assets: names.slice(1).map(asset) })]), /platypus-server_/);
    assert.throws(() => newest([release("v2.0.0", { assets: [...names.map(asset), { name: "x", size: 5, digest: null }] })]), /"x"/);
});

test("finds files on a page that the release does not have", () => {
    const r = newest([release("v2.0.0")]);
    const url = (tag: string, name = "") => `<a href="https://github.com/o/r/releases/download/${tag}/${name}">x</a>`;
    assert.deepEqual(wrongFiles(url("v2.0.0", names[0]) + "<code>checksums<wbr>.txt</code>", r), []);
    assert.deepEqual(wrongFiles(url("v1.9.0", names[0]), r), [`v1.9.0/${names[0]}`]);
    assert.deepEqual(wrongFiles("<code>Get-FileHash platypus-server_windows_amd64<wbr>.exe</code>", r), ["platypus-server_windows_amd64.exe"]);
});
