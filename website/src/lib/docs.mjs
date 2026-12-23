// Loads the Markdown of docs/ as it is: no front matter, no copies. The title
// is the first heading; links between pages, to images and to files of the
// repository are rewritten for the website.
import { existsSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { published, sidebar, slugOf, translated, versions } from "./guides.mjs";
import { ZH, inLang } from "./i18n.mjs";
import { REPOSITORY } from "../../site.config.mjs";

const WEB = process.cwd();
const REPO = path.resolve(WEB, "..");

export { sidebar, versions };

const rootOf = (v) => (v.tag ? path.join(WEB, ".versions", v.tag) : REPO);
export const has = (v, file) => published.has(file) && existsSync(path.join(rootOf(v), "docs", file));
export const urlOf = (v, file) => `/${v.path}/${slugOf(file)}/`;

function rewrite(target, file, v) {
    if (/^([a-z]+:|#|\/)/i.test(target)) return target;
    const [name, hash] = target.split("#");
    const inRepo = path.posix.normalize(path.posix.join("docs", path.posix.dirname(file), name));
    const inDocs = path.posix.relative("docs", inRepo);
    const anchor = hash ? `#${hash}` : "";
    if (has(v, inDocs)) return urlOf(v, inDocs) + anchor;
    if (inDocs.startsWith("zh/") && has(v, inDocs.slice(3))) return inLang(ZH, urlOf(v, inDocs.slice(3))) + anchor;
    if (inDocs.startsWith("screenshots/") && /\.(png|webp|svg)$/.test(inDocs)) return `/docs-images/${v.id}/${inDocs}`;
    const abs = path.join(REPO, inRepo);
    const kind = existsSync(abs) && statSync(abs).isDirectory() ? "tree" : "blob";
    return `${REPOSITORY}/${kind}/${v.tag ?? "main"}/${inRepo}${anchor}`;
}

// links rewrites [text](target), ![alt](target) and [name]: target, outside of code.
export const links = (text, file, v) =>
    text
        .split(/(^[ \t]*(?:```|~~~)[\s\S]*?^[ \t]*(?:```|~~~)[ \t]*$|`[^`\n]+`)/m)
        .map((part, i) =>
            i % 2 ? part : part
                .replace(/(\]\()([^)\s]+)(\)|\s)/g, (_, a, target, z) => a + rewrite(target, file, v) + z)
                .replace(/^(\[[^\]]+\]:\s+)(\S+)/gm, (_, a, target) => a + rewrite(target, file, v)))
        .join("");

// A line break in Markdown shows as a space, which Chinese does not have
// between its characters or beside its punctuation.
const joined = (text) =>
    text
        .replace(/(\p{Script=Han})\n *(?=\p{Script=Han})/gu, "$1")
        .replace(/([\u3000-\u303f\uff00-\uffef])\n *(?![\s#>|-]|```)/g, "$1")
        .replace(/(\S)\n *(?=[\u3000-\u303f\uff00-\uffef])/g, "$1");

/** The ways of install.md: every section that starts the server, with its
 *  first commands, and the one that shows the secret for the first admin, if
 *  it takes one. The quick start shows them too. */
export const INSTALL = "install.md";
const waysOf = (text, headings) =>
    text.split(/^## /m).slice(1).flatMap((section) => {
        const title = section.split("\n")[0];
        const code = section.match(/^```bash\n([\s\S]*?)\n```/m)?.[1];
        const admin = section.split(/^\*\*/m)[1]?.match(/^```bash\n([\s\S]*?)\n```/m)?.[1];
        return code ? [{ title, code, admin, slug: headings.find((h) => h.text === title).slug }] : [];
    });

/** The demo of install.md, the commands in "sh" blocks. Being no "bash" ones,
 *  they make no way of their own. /try/ shows them, the quick start the last. */
const demoOf = (text) => {
    const [start, password, remove, images, guest] = [...text.matchAll(/^```sh\n([\s\S]*?)\n```/gm)].map((m) => m[1]);
    return { start, password, remove, images, guest };
};

// The headings of a translation get the ids of the English ones, so that a link
// to a heading leads to the same place in both languages. One with other
// headings than the English page keeps its own. The Markdown has the ids that
// GitHub makes from the Chinese headings; `ids` has the English ones for them,
// by the address of the page.
const ids = {};
function sameIds(rendered, english, url) {
    const mine = rendered.metadata.headings;
    const same = mine.map((h) => h.depth).join() === english.map((h) => h.depth).join();
    ids[url] = new Map(same ? mine.map((h, i) => [h.slug, english[i].slug]) : []);
    const own = (id) => ids[url].get(id) ?? id;
    rendered.html = rendered.html.replace(/ id="([^"]+)"/g, (_, id) => ` id="${own(id)}"`)
        .replace(/ href="(?:\/zh)?(\/docs\/[^"#]*)?#([^"]+)"/g, (all, page, id) => {
            const target = ids[page ?? url]?.get(decodeURIComponent(id));
            return target ? all.replace(/#.*/, `#${target}"`) : all;
        });
    for (const h of mine) h.slug = own(h.slug);
}

export const docsLoader = {
    name: "platypus-docs",
    async load({ store, renderMarkdown, watcher }) {
        const headings = {}; // of the English pages of main
        // A translation is docs/zh/<file>, of the main branch only.
        const add = async (v, file, lang = "en") => {
            const source = lang === ZH ? `zh/${file}` : file;
            const raw = readFileSync(path.join(rootOf(v), "docs", source), "utf8");
            const text = lang === ZH ? joined(raw) : raw;
            const title = text.match(/^# (.+)$/m)?.[1].replaceAll("`", "") ?? file;
            const intro = text.slice(text.indexOf("\n", text.indexOf("# "))).trim().split("\n\n")[0];
            const rendered = await renderMarkdown(links(text, source, v));
            if (lang === ZH) sameIds(rendered, headings[file], urlOf(v, file));
            else if (!v.tag) headings[file] = rendered.metadata.headings;
            // A box of a task list has no name of its own.
            rendered.html = rendered.html.replace(/<input type="checkbox"( checked)?/g, (box, done) => `${box} aria-label="${done ? "Done" : "Not done"}"`)
                // A corner of a table heads nothing.
                .replace(/<th([^>]*)><\/th>/g, "<td$1></td>");
            store.set({
                id: `${v.id}/${source}`,
                data: {
                    title, file, lang, source: `docs/${source}`, version: v.id, url: inLang(lang, urlOf(v, file)),
                    ways: file === INSTALL ? waysOf(text, rendered.metadata.headings) : [],
                    demo: file === INSTALL ? demoOf(text) : undefined,
                    description: intro.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/[`*]/g, "").replace(/\s+/g, " ").slice(0, 160),
                },
                rendered,
            });
        };
        store.clear();
        for (const v of versions) for (const file of published) if (has(v, file)) await add(v, file);
        // Twice: the first round learns the ids of all pages, for links between them.
        const main = versions.find((v) => !v.tag);
        for (let round = 0; round < 2; round++) for (const file of translated) if (has(main, file)) await add(main, file, ZH);
        watcher?.add(path.join(REPO, "docs"));
        watcher?.on("change", (abs) => {
            const file = path.relative(path.join(REPO, "docs"), abs);
            if (published.has(file)) add(main, file);
            if (file.startsWith("zh/")) add(main, file.slice(3), ZH);
        });
    },
};
