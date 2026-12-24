// Loads the Markdown of docs/ as it is: no front matter, no copies. The title
// is the first heading; links between pages, to images and to files of the
// repository are rewritten for the website.
import { existsSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import type { MarkdownHeading } from "astro";
import type { Loader } from "astro/loaders";
import { z } from "astro/zod";
import { REPOSITORY, SITE } from "../../site.config.ts";
import { REPO, type Version } from "./data.ts";
import { must } from "./util.ts";
import { has, main, published, rootOf, sidebar, slugOf, translatedIn, versions } from "./guides.ts";
import { type Lang, ZH, inLang } from "./i18n.ts";

export { has, sidebar, versions };

export const urlOf = (v: Version, file: string) => `/${v.path}/${slugOf(file)}/`;

/** The page in this version, or the first one that it has. */
export const closest = (v: Version, file: string) => urlOf(v, has(v, file) ? file : must(sidebar.flatMap((s) => s.pages).find((f) => has(v, f)), `a page of ${v.id}`));

function rewrite(target: string, file: string, v: Version): string {
    // The API reference has no file in docs/, so a guide has its whole address: here it is that of the same version.
    if (target.startsWith(`${SITE}/docs/`)) return target.replace(`${SITE}/docs/`, `/${v.path}/`);
    if (/^([a-z]+:|#|\/)/i.test(target)) return target;
    const [name = "", hash] = target.split("#");
    const inRepo = path.posix.normalize(path.posix.join("docs", path.posix.dirname(file), name));
    const inDocs = path.posix.relative("docs", inRepo);
    const anchor = hash ? `#${hash}` : "";
    if (has(v, inDocs)) return urlOf(v, inDocs) + anchor;
    if (inDocs.startsWith("zh/") && has(v, inDocs.slice(3))) return inLang(ZH, urlOf(v, inDocs.slice(3))) + anchor;
    // A Chinese page shows the Chinese picture, docs/zh/screenshots/<name>, if there is one.
    const picture = inDocs.replace(/^zh\//, "");
    if (picture.startsWith("screenshots/") && /\.(png|webp|svg)$/.test(picture))
        return `/docs-images/${v.id}/${existsSync(path.join(rootOf(v), "docs", inDocs)) ? inDocs : picture}`;
    const abs = path.join(REPO, inRepo);
    const kind = existsSync(abs) && statSync(abs).isDirectory() ? "tree" : "blob";
    return `${REPOSITORY}/${kind}/${v.tag ?? "main"}/${inRepo}${anchor}`;
}

// links rewrites [text](target), ![alt](target) and [name]: target, outside of code.
export const links = (text: string, file: string, v: Version) =>
    text
        .split(/(^[ \t]*(?:```|~~~)[\s\S]*?^[ \t]*(?:```|~~~)[ \t]*$|`[^`\n]+`)/m)
        .map((part, i) =>
            i % 2 ? part : part
                .replace(/(\]\()([^)\s]+)(\)|\s)/g, (_, a: string, target: string, end: string) => a + rewrite(target, file, v) + end)
                .replace(/^(\[[^\]]+\]:\s+)(\S+)/gm, (_, a: string, target: string) => a + rewrite(target, file, v)))
        .join("");

// A line break in Markdown shows as a space, which Chinese does not have
// between its characters or beside its punctuation.
export const joined = (text: string) =>
    text
        .replace(/(\p{Script=Han})\n *(?=\p{Script=Han})/gu, "$1")
        .replace(/([\u3000-\u303f\uff00-\uffef])\n *(?![\s#>|-]|\* |\d+\. |```)/g, "$1")
        .replace(/(\S)\n *(?=[\u3000-\u303f\uff00-\uffef])/g, "$1");

/** A page of docs/, of one version and in one language. */
const Page = z.object({
    title: z.string(), file: z.string(), lang: z.enum(["en", ZH]), source: z.string(), version: z.string(), url: z.string(), description: z.string(),
    ways: z.array(z.object({ title: z.string(), code: z.string(), admin: z.string().optional(), slug: z.string() })),
    demo: z.object({ start: z.string(), password: z.string(), remove: z.string(), images: z.string(), guest: z.string() }).optional(),
});
type Page = z.infer<typeof Page>;

/** The ways of install.md: every section that starts the server, with its
 *  first commands, and the one that shows the secret for the first admin, if
 *  it takes one. The quick start shows them too. */
const INSTALL = "install.md";
const waysOf = (text: string, headings: MarkdownHeading[]): Page["ways"] =>
    text.split(/^## /m).slice(1).flatMap((section) => {
        const title = section.split("\n")[0] ?? "";
        const code = section.match(/^```bash\n([\s\S]*?)\n```/m)?.[1];
        const admin = section.split(/^\*\*/m)[1]?.match(/^```bash\n([\s\S]*?)\n```/m)?.[1];
        return code ? [{ title, code, admin, slug: must(headings.find((h) => h.text === title), `install.md: the heading "${title}"`).slug }] : [];
    });

/** The demo of install.md, the commands in "sh" blocks. Being no "bash" ones,
 *  they make no way of their own. /try/ shows them, the quick start the last. */
const demoOf = (text: string): Page["demo"] => {
    const [start, password, remove, images, guest] = [...text.matchAll(/^```sh\n([\s\S]*?)\n```/gm)].map((m) => m[1]);
    return start && password && remove && images && guest ? { start, password, remove, images, guest } : undefined;
};

// The headings of a translation get the ids of the English ones, so that a link
// to a heading leads to the same place in both languages. One with other
// headings than the English page keeps its own. The Markdown has the ids that
// GitHub makes from the Chinese headings; `ids` has the English ones for them,
// by the address of the page.
const ids = new Map<string, Map<string, string>>();
export function sameIds(html: string, mine: MarkdownHeading[], english: MarkdownHeading[], url: string) {
    const same = mine.map((h) => h.depth).join() === english.map((h) => h.depth).join();
    const here = new Map(same ? mine.map((h, i) => [h.slug, english[i]?.slug ?? h.slug]) : []);
    ids.set(url, here);
    const own = (id: string) => here.get(id) ?? id;
    for (const h of mine) h.slug = own(h.slug);
    return html.replace(/ id="([^"]+)"/g, (_, id: string) => ` id="${own(id)}"`)
        .replace(/ href="(?:\/zh)?(\/docs\/[^"#]*)?#([^"]+)"/g, (all: string, page: string | undefined, id: string) => {
            const target = ids.get(page ?? url)?.get(decodeURIComponent(id));
            return target ? all.replace(/#.*/, `#${target}"`) : all;
        });
}

export const docsLoader = {
    name: "platypus-docs",
    schema: Page,
    async load({ store, parseData, renderMarkdown, watcher }) {
        const english = new Map<string, MarkdownHeading[]>(); // the headings of the English pages, by their address
        // A translation is docs/zh/<file>.
        const add = async (v: Version, file: string, lang: Lang = "en") => {
            const source = lang === ZH ? `zh/${file}` : file;
            const raw = readFileSync(path.join(rootOf(v), "docs", source), "utf8");
            const text = lang === ZH ? joined(raw) : raw;
            const title = text.match(/^# (.+)$/m)?.[1]?.replaceAll("`", "") ?? file;
            const intro = text.slice(text.indexOf("\n", text.indexOf("# "))).trim().split("\n\n")[0] ?? "";
            const rendered = await renderMarkdown(links(text, source, v));
            const headings = rendered.metadata?.headings ?? [];
            if (lang === ZH) rendered.html = sameIds(rendered.html, headings, english.get(urlOf(v, file)) ?? [], urlOf(v, file));
            else english.set(urlOf(v, file), headings);
            // A box of a task list has no name of its own.
            rendered.html = rendered.html.replace(/<input type="checkbox"( checked)?/g, (box: string, done: string | undefined) => `${box} aria-label="${done ? "Done" : "Not done"}"`)
                // A corner of a table heads nothing.
                .replace(/<th([^>]*)><\/th>/g, "<td$1></td>");
            const data: Page = {
                title, file, lang, source: `docs/${source}`, version: v.id, url: inLang(lang, urlOf(v, file)),
                ways: file === INSTALL ? waysOf(text, headings) : [],
                demo: file === INSTALL ? demoOf(text) : undefined,
                description: intro.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/[`*]/g, "").replace(/\s+/g, " ").slice(0, 160),
            };
            const id = `${v.id}/${source}`;
            store.set({ id, data: await parseData({ id, data }), rendered });
        };
        store.clear();
        for (const v of versions) for (const file of published) if (has(v, file)) await add(v, file);
        // Twice: the first round learns the ids of all pages, for links between them.
        for (let round = 0; round < 2; round++) for (const v of versions) for (const file of translatedIn(v)) if (has(v, file)) await add(v, file, ZH);
        watcher?.add(path.join(REPO, "docs"));
        watcher?.on("change", (abs) => {
            const file = path.relative(path.join(REPO, "docs"), abs);
            if (published.has(file)) add(main, file);
            if (file.startsWith("zh/")) add(main, file.slice(3), ZH);
        });
    },
} satisfies Loader;
