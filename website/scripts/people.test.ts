import assert from "node:assert/strict";
import { test } from "node:test";
import sharp from "sharp";
import { withCommits } from "../src/lib/contributors.ts";
import { Comments, checked } from "../src/lib/data.ts";
import { added, cleanLink, cleanName, commenters, contributors, corrected, firstYear, imageFrom, smaller } from "./people.ts";

const user = (login: string, id: unknown, more = {}) => ({ login, id, type: "User", avatar_url: `https://avatars.githubusercontent.com/u/${id}?v=4`, ...more });

test("contributors are people, in GitHub's order", () => {
    const found = contributors([user("b", 2), user("robot[bot]", 3, { type: "Bot" }), user("a", 1)]);
    assert.deepEqual(found.map((p) => p.name), ["b", "a"]);
    assert.equal(found[0]?.link, "https://github.com/WangYihang/Platypus/commits?author=b");
    assert.throws(() => contributors({ message: "rate limit" }), /list/);
    assert.throws(() => contributors([]), /nobody/);
});

test("the first year is a fact or missing", () => {
    const on = (...dates: string[]) => dates.map((date) => ({ commit: { author: { date } } }));
    assert.equal(firstYear(on("2022-01-01T00:00:00Z", "2020-05-05T00:00:00Z"), 2), "2020");
    assert.equal(firstYear(on("2020-05-05T00:00:00Z"), 101), "2020");
    // There are more commits than the list of contributors knew, or fewer.
    assert.equal(firstYear(on("2020-05-05T00:00:00Z"), 2), undefined);
    assert.equal(firstYear([], 100), undefined);
    assert.throws(() => firstYear({ message: "rate limit" }, 1), /commits/);
});

test("what a contributor did, one commit or more, and nothing without a year", () => {
    const words = { contributors: "", next: "", become: "", maintainer: "M", commits: "[n] commits, first in [year]", commit: "1 commit, in [year]" };
    const p = { id: "a", name: "a", link: null, picture: null };
    const shown = withCommits([{ ...p, commits: 3, first: "2020" }, { ...p, commits: 1, first: "2021", maintainer: true }, { ...p, commits: 3 }, p], words);
    assert.deepEqual(shown.map((x) => [x.did, x.note]), [["3 commits, first in 2020", undefined], ["1 commit, in 2021", "M"], [undefined, undefined], [undefined, undefined]]);
});

test("a login or an id that is none does not get in", () => {
    assert.deepEqual(contributors([user("ok", 1), user("../x", 2), user('a"><script>', 3), user("c", "../../4")]).map((p) => p.name), ["ok"]);
});

test("pictures come from the two known hosts only", () => {
    assert.ok(imageFrom("https://avatars.githubusercontent.com/u/1"));
    assert.ok(imageFrom("https://images.opencollective.com/somebody/426badd/logo/192.png"));
    // What Open Collective gives for a profile without a picture.
    assert.equal(imageFrom("https://images.opencollective.com/guest-b542e157/avatar/192.png"), null);
    for (const u of ["http://avatars.githubusercontent.com/u/1", "https://avatars.githubusercontent.com.evil.example/u/1", "https://169.254.169.254/", "https://avatars.githubusercontent.com:8443/u/1", "file:///etc/passwd", null]) assert.equal(imageFrom(u), null);
});

test("the pictures of who wrote a comment come from the number of the account", () => {
    const [a, b] = commenters([{ by: "a", user: 1 }, { by: "b", user: 2, name: "B\nC" }]);
    assert.deepEqual([a?.name, a?.link, imageFrom(a?.source)], ["a", "https://github.com/a", "https://avatars.githubusercontent.com/u/1?s=192"]);
    assert.equal(b?.name, "B C");
    const comment = { by: "a", user: 1, day: "2020-01-01", in: "issues/1", id: 1, lang: "en", text: "x" };
    assert.equal(checked(Comments, [comment], "comments").length, 1);
    assert.throws(() => checked(Comments, [{ ...comment, user: "1/../2" }], "comments"), /number/);
    assert.throws(() => checked(Comments, [{ ...comment, by: "../a" }], "comments"), /login/);
});

test("names are one short line, links are https", () => {
    assert.equal(cleanName("  A\n\tB\u202Egnp.exe\u0000 "), "A B gnp.exe");
    assert.equal([...cleanName("😀".repeat(99))].length, 60);
    assert.equal(cleanLink("https://example.com"), "https://example.com/");
    for (const l of ["javascript:alert(1)", "http://example.com", "data:text/html,x", "https://user:pw@example.com", "//example.com", `https://example.com/${"x".repeat(300)}`, {}, null]) assert.equal(cleanLink(l), null);
});

test("data/people.yaml leaves out, corrects and adds", () => {
    const p = (key: string) => ({ key, id: key, name: "n", link: "https://example.com/", source: "s" });
    const found = corrected([p("github:A"), p("opencollective:b"), p("opencollective:c"), p("opencollective:d"), p("opencollective:e")], {
        "github:a": { leave_out: true }, "opencollective:b": { name: "" }, "opencollective:c": { name: "New", picture: false }, "opencollective:d": { level: 100, until: new Date("2027-06-30") },
    });
    assert.deepEqual(found.map((x) => [x.name, x.link, x.source]), [["", null, null], ["New", "https://example.com/", null], ["n", "https://example.com/", "s"], ["n", "https://example.com/", "s"]]);
    assert.deepEqual(found.map((x) => x.set), [undefined, undefined, { level: 100, until: "2027-06-30" }, undefined]);
    assert.equal(corrected([p("github:a")], null).length, 1);
    assert.throws(() => corrected([p("opencollective:b")], { "opencollective:b": { level: 50, until: "2027-06-30" } }), /level/);
    assert.deepEqual(added([{ id: "x", name: "X", level: 25, until: "2027-06-30" }])[0]?.set, { level: 25, until: "2027-06-30" });
    assert.throws(() => added([{ id: "../x", name: "X", level: 25, until: "2027-06-30" }]), /id/);
    assert.throws(() => added([{ id: "x", name: "X", level: 25 }]), /until/);
});

const png = (width: number, height: number, background: string) => sharp({ create: { width, height, channels: 4, background } }).png().toBuffer();

test("pictures are made again, small", async () => {
    const face = await smaller(await png(500, 300, "#123456"), false);
    assert.deepEqual([face.width, face.height, (await sharp(face.bytes).metadata()).format], [96, 96, "webp"]);
    const wide = await smaller(await png(2000, 200, "#123456"), true);
    assert.deepEqual([wide.width, wide.height], [480, 48]);
    assert.equal(wide.light, false); // it has a ground of its own
});

test("a dark logo without a ground gets a light one", async () => {
    const logo = async (colour: string) => sharp(await png(200, 100, "#0000")).composite([{ input: await png(80, 40, colour) }]).png().toBuffer();
    assert.equal((await smaller(await logo("#111"), true)).light, true);
    assert.equal((await smaller(await logo("#fff"), true)).light, false);
});

test("what is no picture, or too large, is refused", async () => {
    for (const text of ['<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><script/></svg>', "<!doctype html>", "", "GIF89a<script>"]) await assert.rejects(smaller(Buffer.from(text), true));
    await assert.rejects(smaller(await png(6000, 6000, "#000"), true), /pixel/i);
});
