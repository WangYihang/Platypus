import assert from "node:assert/strict";
import { test } from "node:test";

import { joined } from "../src/lib/docs.ts";

test("Chinese lines are joined, but no list item or block with the line before", () => {
    assert.equal(joined("第一行，\n第二行"), "第一行，第二行");
    for (const next of ["* 一项", "- 一项", "2. 一项", "> 引用", "| 表 |", "```sh", "# 标题"]) assert.equal(joined(`说明：\n${next}`), `说明：\n${next}`);
});
