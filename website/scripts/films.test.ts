import assert from "node:assert/strict";
import { existsSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { type Film, WEB, read, readFilms } from "../src/lib/data.ts";
import { allFilms, clock, filmsOn, listed, placeIn, posterOf, videoList } from "../src/lib/films.ts";
import { ZH } from "../src/lib/i18n.ts";
import { idsOf, published, translated } from "../src/lib/guides.ts";

const film = (more: Partial<Film>): Film => ({ id: "x", release: "v2.2.0", on: "a.md", zh: { file: "x-zh-v1.mp4", seconds: 30, title: "x", text: "x" }, ...more });

test("a film waits for its release and for its language", () => {
    const shown = (newest: string, tag?: string, lang: "en" | typeof ZH = ZH) => filmsOn("a.md", lang, tag, [film({})], newest).length;
    assert.equal(shown("v2.1.0"), 0);
    assert.equal(shown("v2.2.0"), 1);
    assert.equal(shown("v2.10.0"), 1);
    assert.equal(shown("v2.2.0", "v2.1.0"), 0);
    assert.equal(shown("v2.2.0", "v2.2.0"), 1);
    assert.equal(shown("v2.1.0", "v2.2.0"), 0, "docs of a release that is not out");
    assert.equal(shown("v2.2.0", undefined, "en"), 0);
});

test("the page of all films has each one once, with its guide", () => {
    const films = [film({ id: "a", on: "/", more: "b.md#c" }), film({ id: "b", on: "a.md#d" }), film({ id: "c", release: "v2.3.0" })];
    assert.deepEqual(allFilms(ZH, undefined, films, "v2.2.0").map((f) => [f.id, f.guide]), [["a", "b.md#c"], ["b", "a.md#d"]]);
    assert.deepEqual(allFilms("en", undefined, films, "v2.3.0"), []);
    const listed = [film({ zh: { file: "x-zh-v1.mp4", seconds: 30, title: "x", text: "x", only_listed: true } })];
    assert.deepEqual(allFilms(ZH, undefined, listed, "v2.2.0").map((f) => f.guide), ["a.md"]);
    assert.deepEqual(filmsOn("a.md", ZH, undefined, listed, "v2.2.0"), []);
    for (const f of allFilms(ZH)) assert.ok(f.guide, `${f.id}: "more" is missing`);
});

test("a replaced film is not on the page of all films, but leads to the other there", () => {
    const films = [film({ id: "new" }), film({ id: "old", on: "/", replaced_by: "new" })];
    assert.deepEqual(listed(ZH, undefined, films, "v2.2.0").map((f) => [f.id, ...f.instead]), [["new", "old"]]);
    assert.deepEqual(filmsOn("/", ZH, undefined, films, "v2.2.0").map((f) => f.id), ["old"]);
});

test("both pages have films, and every replaced one its other film", () => {
    for (const lang of ["en", ZH] as const) {
        const shown = listed(lang), ids = shown.map((f) => f.id);
        assert.deepEqual(ids, ["guest-wifi", "two-networks", "cloud-agent", "through-a-neighbour", "better-ways", "side-by-side"]);
        assert.deepEqual(shown.flatMap((f) => f.instead), lang === ZH ? ["wrong-rule"] : []);
    }
    assert.deepEqual(filmsOn("/", ZH).map((f) => f.id), ["wrong-rule", "cloud-agent"]);
    assert.deepEqual(filmsOn("/", "en"), []);
    for (const { id, replaced_by } of readFilms()) assert.ok(!replaced_by || readFilms().some((f) => f.id === replaced_by), `${id}: no film ${replaced_by}`);
});

test("the video server is told of each film in each language, with its place on the page of all films", () => {
    const both = film({ id: "a", en: { file: "a-en-v1.mp4", seconds: 20, title: "a", text: "a" } });
    assert.deepEqual(videoList([both, film({ id: "b", release: "v2.3.0" })], "v2.2.0"), [{ id: "a-en", title: "a", page: "/videos/#a", seconds: 20 }, { id: "a-zh", title: "x", page: "/zh/videos/#a", seconds: 30 }]);
    for (const { id } of videoList()) assert.match(id, /^[\w.-]{1,200}$/);
});

test("a film goes before the first section or below its heading", () => {
    const html = '<h1 id="t">T</h1><p>x</p><h2 id="a">A</h2><p>y</p>';
    assert.equal(html.slice(placeIn(html)), '<h2 id="a">A</h2><p>y</p>');
    assert.equal(html.slice(placeIn(html, "a")), "<p>y</p>");
    assert.equal(placeIn(html, "b"), -1);
    assert.equal(clock(96), "1:36");
});

test("every film has a page, a small poster, and every poster a film", () => {
    const posters = new Set<string>();
    for (const { id, on, more, en, zh } of readFilms()) {
        const [page = "", heading] = on.split("#");
        for (const file of [page, more?.split("#")[0]]) assert.ok(!file || file === "/" || (published.has(file) && translated.includes(file)), `${id}: no page ${file}`);
        if (page === "/") assert.ok(heading === undefined || heading === "cloud-agent", `${id}: the first page has no place ${on}`);
        else assert.ok(idsOf(read(`docs/${page}`)).includes(heading ?? idsOf(read(`docs/${page}`))[1] ?? ""), `${id}: ${on} has no such heading`);
        assert.ok(en ?? zh, `${id}: no language`);
        for (const { file, only_listed } of [en, zh].flatMap((x) => x ?? [])) for (const diagram of page === "/" && !only_listed ? [false, true] : [false]) {
            const poster = path.join(WEB, "public", posterOf(file, diagram));
            assert.ok(existsSync(poster) && statSync(poster).size < 60_000, `${poster} is missing, or 60 kB or more`);
            posters.add(path.basename(poster));
        }
    }
    assert.deepEqual(readdirSync(path.join(WEB, "public/films")).sort(), [...posters].sort());
});
