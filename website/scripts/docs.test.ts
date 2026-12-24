import assert from "node:assert/strict";
import { test } from "node:test";

import path from "node:path";

import { read } from "../src/lib/data.ts";
import { joined } from "../src/lib/docs.ts";
import { published, related } from "../src/lib/guides.ts";

// A missing section stops the build (src/lib/related.ts).
test("every guide leads on to others", () => {
    for (const [file, targets] of Object.entries(related)) {
        const files = targets.map((x) => x.split("#")[0] ?? "");
        assert.ok(published.has(file), `related: ${file} is not in the sidebar`);
        assert.ok(targets.length >= 2 && targets.length <= 4 && new Set(targets).size === targets.length, `related: ${file} needs 2 to 4 different links`);
        assert.ok(!files.includes(file), `related: ${file} leads to itself`);
        for (const f of files) assert.ok(published.has(f), `related: ${file} leads to ${f}, which is not in the sidebar`);
    }
    for (const file of published) {
        if (related[file]) continue;
        const links = new Set([...read(`docs/${file}`).matchAll(/\]\(([^)\s:#]+\.md)/g)].map((m) => path.posix.join(path.posix.dirname(file), m[1] ?? "")));
        links.delete(file);
        assert.ok([...links].filter((f) => published.has(f)).length >= 3, `${file} has links to fewer than 3 other guides: add it to "related" in data/docs.yaml`);
    }
});

test("Chinese lines are joined, but no list item or block with the line before", () => {
    assert.equal(joined("第一行，\n第二行"), "第一行，第二行");
    for (const next of ["* 一项", "- 一项", "2. 一项", "> 引用", "| 表 |", "```sh", "# 标题"]) assert.equal(joined(`说明：\n${next}`), `说明：\n${next}`);
});
