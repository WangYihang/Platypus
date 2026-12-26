// The real guides, as Help shows them.
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router-dom";
import { afterAll, describe, expect, it } from "vitest";

import { prepareGuides } from "./prepare";
import type { Guide } from "./types";
import { type Spec, readReference } from "@/lib/apiReference";
import { GUIDES } from "@/lib/docsLinks";
import { helpPath } from "@/lib/guideLinks";
import { apiPath } from "@/pages/help/api/slug";
import GuideText from "@/pages/help/GuideText";

const ROOT = path.resolve(import.meta.dirname, "../../../..");
const TAG = "v9.8.7";
const FILES = "https://github.com/WangYihang/Platypus/";

function render(guide: Guide, pictures: string[]) {
    const shown = Object.fromEntries(pictures.map((p) => [p, { src: `/${p}`, width: 1, height: 1 }]));
    return renderToStaticMarkup(createElement(MemoryRouter, { initialEntries: [`/help/${guide.slug}`] }, createElement(GuideText, { guide, pictures: shown, tag: TAG })));
}
const values = (html: string, attribute: string) => [...html.matchAll(new RegExp(` ${attribute}="([^"]*)"`, "g"))].map((m) => m[1]!);

const API = readReference(JSON.parse(readFileSync(path.join(ROOT, "docs/swagger.json"), "utf8")) as Spec).flatMap((g) => [apiPath(), apiPath(g.id), ...g.operations.map((op) => apiPath(g.id, op.id))]);

/** The pages, and every address a link may lead to. */
const places = (lang: "en" | "zh") => {
    const { groups, pictures } = prepareGuides(ROOT, lang);
    const pages = groups.flatMap((g) => g.guides).map((guide) => ({ guide, html: render(guide, pictures) }));
    return { pictures, pages, known: new Set([...API, ...pages.flatMap(({ guide, html }) => [`/help/${guide.slug}`, ...values(html, "id").map((id) => `/help/${guide.slug}#${id}`)])]) };
};
const shown = { en: places("en"), zh: places("zh") };

describe.each(["en", "zh"] as const)("the guides in %s", (lang) => {
    const { pages, known, pictures } = shown[lang];

    it("lead to guides, headings and files that exist", () => {
        const wrong = pages.flatMap(({ guide, html }) =>
            values(html, "href").filter((href) => {
                if (href.startsWith("/")) return !known.has(href);
                const [, kind, file = ""] = new RegExp(`^${FILES}(blob|tree)/${TAG}/([^#]+)`).exec(href) ?? [];
                return kind ? !existsSync(path.join(ROOT, file)) : !/^(https?|mailto):/.test(href);
            }).map((href) => `${guide.slug}: ${href}`),
        );
        expect(wrong).toEqual([]);
        // A picture that is only linked would not be there.
        expect(pictures.filter((p) => !existsSync(path.join(ROOT, "docs", p)))).toEqual([]);
        expect(new Set(pages.flatMap(({ html }) => values(html, "src")))).toEqual(new Set(pictures.map((p) => `/${p}`)));
    });

    it("have every heading in the list of contents, once", () => {
        for (const { guide, html } of pages) {
            const headings = [...html.matchAll(/<h[2-6] id="([^"]*)"/g)].map((m) => m[1]);
            expect(headings, guide.slug).toEqual(guide.headings.map((h) => h.id));
            expect(new Set(headings).size, guide.slug).toBe(headings.length);
        }
    });
});

it("links of the web UI lead to a guide and a heading", () => {
    const links = (Object.keys(GUIDES) as (keyof typeof GUIDES)[]).map(helpPath);
    expect(links).toContain("/help/plugins/users#setting-up-a-marketplace");
    expect(links.filter((link) => !shown.en.known.has(link) || !shown.zh.known.has(link))).toEqual([]);
});

describe("a small set of guides", () => {
    const root = mkdtempSync(path.join(tmpdir(), "guides-"));
    afterAll(() => rmSync(root, { recursive: true }));
    const write = (file: string, text: string) => {
        mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
        writeFileSync(path.join(root, file), text);
    };
    write("website/data/docs.yaml", "sidebar:\n  - { title: Use, zh: 使用, pages: [a.md, sub/B_C.md] }\n");
    write("docs/a.md", "# A\n\nIntro\n\n## First\n\n```sh\n# no heading [x](y.md)\n```\n\n## Second\n");
    write("docs/zh/a.md", "# 甲\n\n第一行\n第二行，[第二节](#第二)、[乙](sub/B_C.md#top)\n\n## 第一\n\n## 第二\n\n![图](shot.webp) ![只有英文](only.webp)\n");
    write("docs/sub/B_C.md", "# B\n\n<a id=\"top\"></a>[A](../a.md#second), [title](../a.md#a), [private](../design/x.md#y), [folder](../design), [out](https://example.com/), [route](https://platypus.overflow.host/docs/api-reference/hosts/#list_hosts)\n\n<script>alert(1)</script><img src=x onerror=alert(1)>\n\n[bad](javascript:alert(1))\n");
    write("docs/design/x.md", "");
    write("docs/zh/shot.webp", "");
    write("docs/only.webp", "");
    const { groups, pictures } = prepareGuides(root, "zh");
    const [a, b] = groups[0]!.guides as [Guide, Guide];

    it("takes the Chinese text and pictures with the English ids, and the English text where there is no other", () => {
        expect(groups[0]!.title).toBe("使用");
        expect(a).toMatchObject({ slug: "a", title: "甲", lang: "zh", headings: [{ text: "第一", id: "first" }, { text: "第二", id: "second" }] });
        expect(a.text).toContain("第一行第二行，[第二节](/help/a#second)、[乙](/help/sub/b-c#top)");
        expect(pictures).toEqual(["zh/shot.webp", "only.webp"]);
        expect(b).toMatchObject({ slug: "sub/b-c", title: "B", lang: "en", headings: [] });
        expect(prepareGuides(root, "en").groups[0]!.guides[0]!.text).toContain("# no heading [x](y.md)");
    });

    it("links to files that are not published at the tag, and runs no HTML", () => {
        const html = render(b, pictures);
        expect(values(html, "href")).toEqual(["/help/a#second", "/help/a", `${FILES}blob/${TAG}/docs/design/x.md#y`, `${FILES}tree/${TAG}/docs/design`, "https://example.com/", "/help/api-reference/hosts#list_hosts", ""]);
        expect(values(html, "id")).toEqual(["top"]);
        expect(html).not.toMatch(/<script|onerror|<img|javascript/);
    });

    it("has those of an edition at the end of a group, with links both ways", () => {
        const own = path.join(root, "own");
        write("own/docs/sidebar.yaml", "sidebar:\n  - { title: Use, zh: 使用, pages: [e.md] }\n  - { title: More, zh: 更多, pages: [f.md] }\n");
        write("own/docs/e.md", "# E\n\n[A](a.md#second) ![shot](e.webp)\n");
        write("own/docs/zh/e.md", "# 戊\n\n[甲](a.md#第二) [己](f.md) ![图](e.webp)\n");
        write("own/docs/f.md", "# F\n");
        write("own/docs/zh/e.webp", "");
        const [use, more] = prepareGuides(root, "zh", own).groups;
        expect(use!.guides.map((g) => [g.slug, g.ofEdition])).toEqual([["a", undefined], ["sub/b-c", undefined], ["e", true]]);
        expect(use!.guides[2]).toMatchObject({ title: "戊", lang: "zh" });
        expect(use!.guides[2]!.text).toContain("[甲](/help/a#second) [己](/help/f) ![图](zh/e.webp)");
        expect(more).toMatchObject({ title: "更多", guides: [{ slug: "f", lang: "en" }] });
        expect(prepareGuides(root, "zh").groups).toHaveLength(1);
    });
});
