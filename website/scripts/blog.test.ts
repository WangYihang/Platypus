import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { readPosts } from "../src/lib/blog.ts";

const post = { title: "Title", description: "What it is about", date: "2026-07-31", draft: false };
type Front = Partial<Record<keyof typeof post, string | boolean>>;

/** Reads a blog with these files, each with the front matter of `post` and its own changes. */
function read(files: Record<string, Front>, drafts = false) {
    const dir = mkdtempSync(path.join(tmpdir(), "blog-"));
    try {
        mkdirSync(path.join(dir, "zh"));
        for (const [file, front] of Object.entries(files)) writeFileSync(path.join(dir, file), `---\n${Object.entries({ ...post, ...front }).map(([k, v]) => `${k}: ${v}\n`).join("")}---\n\nText\n`);
        return readPosts(dir, drafts).map((p) => p.name);
    } finally { rmSync(dir, { recursive: true }); }
}

test("a draft is shown by pnpm dev only, also when it is not complete", () => {
    const files = { "a.md": { draft: true, date: "YYYY-MM-DD", description: "" } };
    assert.deepEqual(read(files), []);
    assert.deepEqual(read(files, true), ["a.md"]);
});

test("published posts are there in both languages, the newest first, without drafts", () => {
    const files = { "a.md": {}, "zh/a.md": {}, "b.md": { date: "2026-08-01" }, "zh/b.md": { date: "2026-08-01" }, "c.md": { draft: true }, "zh/c.md": { draft: true } };
    assert.deepEqual(read(files), ["b.md", "zh/b.md", "a.md", "zh/a.md"]);
});

test("a published post that is not complete stops the build", () => {
    const wrong: [Record<string, Front>, RegExp][] = [
        [{ "a.md": {} }, /zh\/a\.md is missing/],
        [{ "zh/a.md": {} }, /\na\.md is missing/],
        [{ "a.md": {}, "zh/a.md": { draft: true } }, /zh\/a\.md: still a draft/],
        [{ "a.md": { date: "YYYY-MM-DD" }, "zh/a.md": {} }, /a\.md: .* needs a date .* not "YYYY-MM-DD"/],
        [{ "a.md": { date: "2026-02-30" }, "zh/a.md": { date: "2026-02-30" } }, /needs a date/],
        [{ "a.md": { date: "2026-08-01" }, "zh/a.md": {} }, /different dates/],
        [{ "a.md": {}, "zh/a.md": { description: "" } }, /zh\/a\.md: .* needs a description/],
        [{ "A b.md": {}, "zh/A b.md": {} }, /the name may have/],
    ];
    for (const [files, message] of wrong) assert.throws(() => read(files), message);
});
