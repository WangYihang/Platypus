import assert from "node:assert/strict";
import { test } from "node:test";
import { figures, quoted } from "./figures.ts";

const repo = { stargazers_count: 9, forks_count: 3 };
const release = (tag: string, year: number, ...counts: number[]) => ({ tag_name: tag, published_at: `${year}-01-01T00:00:00Z`, assets: counts.map((n) => ({ download_count: n })) });
const releases = [release("v2.0.0", 2027, 5), release("v1.0.0", 2018, 10, 20)];

test("counts the downloads of version 2 on their own", () => {
    assert.deepEqual(figures(repo, releases, "2027-02-01"), { day: "2027-02-01", stars: 9, forks: 3, downloads: 35, downloads2: 5, since: "2018" });
});

test("refuses an answer without the figures", () => {
    assert.throws(() => figures({ message: "API rate limit exceeded" }, releases, "2027-02-01"), /stars/);
    assert.throws(() => figures(repo, { message: "x" }, "2027-02-01"));
    assert.throws(() => figures(repo, Array(100).fill(releases[0]), "2027-02-01"), /page/);
});

test("a quote has the words of the original, in their order", () => {
    const original = "Hello.\r\nIt works\nwell, thank you. Bye.";
    assert.ok(quoted("… It works well, thank you. …", original));
    assert.ok(quoted("Hello. … Bye.", original));
    assert.ok(!quoted("Bye. … Hello.", original));
    assert.ok(!quoted("It works very well", original));
});
