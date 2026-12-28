import assert from "node:assert/strict";
import { test } from "node:test";

import { CHOSEN, compact, comparison, matrixOf } from "../src/lib/comparison.ts";
import { read } from "../src/lib/data.ts";
import { ZH } from "../src/lib/i18n.ts";

test("both languages of the comparison have the same answers", () => {
    const en = comparison("en"), zh = comparison(ZH);
    assert.deepEqual(zh.products, en.products);
    assert.deepEqual(zh.rows.map((r) => r.cells.map((c) => c.status)), en.rows.map((r) => r.cells.map((c) => c.status)));
    for (const { name, cells } of [...en.rows, ...zh.rows]) assert.equal(cells.length, en.products.length, name);
});

test("the first page also shows what Platypus does not do", () => {
    const { products, rows } = compact(ZH);
    assert.equal(products[0], "Platypus");
    assert.equal(rows.length, CHOSEN.length);
    assert.ok(rows.some((r) => r.cells[0]?.status === "no" && r.cells.some((c) => c.status === "yes")));
});

test("a cell needs a sign and a word", () => {
    const table = (cell: string) => `| | Platypus | SSH |\n|---|---|---|\n| Files | ✓ Yes | ${cell} |`;
    assert.deepEqual(matrixOf(table("– No")).rows[0]?.cells[1], { status: "no", word: "No" });
    for (const cell of ["✓", "Yes", "maybe"]) assert.throws(() => matrixOf(table(cell)), /is no sign with a word/);
});

// The numbers beside the matrix, as docs/performance.md has them.
test("the measured numbers are those of the guide", () => {
    for (const lang of ["", "zh/"]) {
        const guide = read(`docs/${lang}performance.md`), row = (from: RegExp) => guide.split("\n").filter((l) => from.test(l)).join("\n");
        for (const [line, number] of [[/^\| .*500 (hosts|台)/, "3.3"], [/^\| (Memory, normally|.*内存.*(平时|通常|一般|正常))/, "33 MB"], [/^\| (Memory of the server|服务端.*内存)/, "2.3 GB"]] as const)
            assert.match(row(line), new RegExp(number.replace(".", "\\.")), `docs/${lang}performance.md: ${number}`);
    }
    for (const lang of ["en", "zh"]) for (const number of ["5,000", "2.3 GB", "3.3", "33 MB", "99 MB"]) {
        // The highest memory of an agent is in the guide only.
        assert.ok(number === "99 MB" || read(`website/src/i18n/landing.${lang}.yaml`).split("\ncompare:")[1]?.replaceAll("\u00a0", " ").includes(number), `landing.${lang}.yaml: ${number}`);
        assert.ok(read(lang === "en" ? "docs/comparison.md" : "docs/zh/comparison.md").includes(number), `comparison.md, ${lang}: ${number}`);
    }
});
