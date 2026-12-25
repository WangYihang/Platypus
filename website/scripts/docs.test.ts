import assert from "node:assert/strict";
import { test } from "node:test";

import path from "node:path";

import { read } from "../src/lib/data.ts";
import { joined, slugOf } from "../../desktop/frontend/src/lib/guideText.ts";
import { GUIDES } from "../../desktop/frontend/src/lib/docsLinks.ts";
import { corrections, idsOf, published, related, translated, wrongCorrections } from "../src/lib/guides.ts";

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

// The docs of a release are those of the tree it was made from, so this holds for them too.
test("every guide that the web UI links to is there, in both languages, with its section", () => {
    for (const link of Object.values(GUIDES)) {
        const [page, id] = link.split("/#");
        const file = [...published].find((f) => slugOf(f) === page?.replace(/\/$/, ""));
        assert.ok(file && translated.includes(file), `${link}: no such page in both languages`);
        assert.ok(!id || idsOf(read(`docs/${file}`)).includes(id), `${link}: docs/${file} has no such heading`);
    }
});

test("a correction names a release, pages it has and a section of main or of a release", () => {
    const one = { version: "v2.0.0", pages: ["upgrading.md"], en: "x", zh: "x", link: "upgrading.md#with-one-command" };
    const ofRelease = (v: { tag?: string | undefined }, file: string) => file !== "alerts.md" || !v.tag; // as if the release had no such page
    assert.deepEqual(wrongCorrections([...corrections, one], ofRelease), []);
    for (const [change, says] of [
        [{ version: "v9.9.9" }, /"v9\.9\.9" is no release/], [{ version: "main" }, /"main" is no release/], [{ pages: ["upgrading.md", "alerts.md"] }, /v2\.0\.0 has no page alerts\.md/],
        [{ link: "upgrading.md#no-such-heading" }, /has no such heading/], [{ in: "v9.9" }, /"v9\.9" is no version/],
    ] as const) {
        const wrong = wrongCorrections([{ ...one, ...change, pages: [...(("pages" in change && change.pages) || one.pages)] }], ofRelease);
        assert.equal(wrong.length, 1);
        assert.match(wrong[0] ?? "", says);
    }
    assert.match(wrongCorrections([{ ...one, link: "missing.md" }], (_, f) => f !== "missing.md").join(), /main has no such page/);
});

test("Chinese lines are joined, but no list item or block with the line before", () => {
    assert.equal(joined("第一行，\n第二行"), "第一行，第二行");
    for (const [text, line] of [
        ["保存在服务端\n不在了", "保存在服务端不在了"], ["> 服务端\n> 不在了\n> 也行", "> 服务端不在了也行"], ["> 命令，\n> 点击", "> 命令，点击"],
        ["一条\n“新的”\n告警", "一条“新的”告警"], ["见\n**粗体**\n和\n[链接](a.md)\n里", "见**粗体**和[链接](a.md)里"],
    ] as const) assert.equal(joined(text), line);
    for (const text of ["一段\n> 引用", "> 一段\n>\n> 二段", "**一句。**\n下一句", "使用\nagent"]) assert.equal(joined(text), text);
    for (const next of ["* 一项", "- 一项", "2. 一项", "> 引用", "| 表 |", "```sh", "# 标题"]) assert.equal(joined(`说明：\n${next}`), `说明：\n${next}`);
});
