// Loads the Markdown of docs/ as it is: no front matter, no copies. The title
// is the first heading; links between pages, to images and to files of the
// repository are rewritten for the website.
import { existsSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { REPOSITORY } from "../../site.config.mjs";

const WEB = process.cwd();
const REPO = path.resolve(WEB, "..");

export const { versions, sidebar } = load(readFileSync(path.join(WEB, "data/docs.yaml"), "utf8"));
const published = new Set(sidebar.flatMap((s) => s.pages));

const rootOf = (v) => (v.tag ? path.join(WEB, ".versions", v.tag) : REPO);
const slugOf = (file) => file.replace(/\.md$/, "").toLowerCase().replaceAll("_", "-");
export const has = (v, file) => published.has(file) && existsSync(path.join(rootOf(v), "docs", file));
export const urlOf = (v, file) => `/${v.path}/${slugOf(file)}/`;

function rewrite(target, file, v) {
    if (/^([a-z]+:|#|\/)/i.test(target)) return target;
    const [name, hash] = target.split("#");
    const inRepo = path.posix.normalize(path.posix.join("docs", path.posix.dirname(file), name));
    const inDocs = path.posix.relative("docs", inRepo);
    const anchor = hash ? `#${hash}` : "";
    if (has(v, inDocs)) return urlOf(v, inDocs) + anchor;
    if (inDocs.startsWith("screenshots/") && /\.(png|webp|svg)$/.test(inDocs)) return `/docs-images/${v.id}/${inDocs}`;
    const abs = path.join(REPO, inRepo);
    const kind = existsSync(abs) && statSync(abs).isDirectory() ? "tree" : "blob";
    return `${REPOSITORY}/${kind}/${v.tag ?? "main"}/${inRepo}${anchor}`;
}

// links rewrites [text](target), ![alt](target) and [name]: target, outside of code.
const links = (text, file, v) =>
    text
        .split(/(^[ \t]*(?:```|~~~)[\s\S]*?^[ \t]*(?:```|~~~)[ \t]*$|`[^`\n]+`)/m)
        .map((part, i) =>
            i % 2 ? part : part
                .replace(/(\]\()([^)\s]+)(\)|\s)/g, (_, a, target, z) => a + rewrite(target, file, v) + z)
                .replace(/^(\[[^\]]+\]:\s+)(\S+)/gm, (_, a, target) => a + rewrite(target, file, v)))
        .join("");

export const docsLoader = {
    name: "platypus-docs",
    async load({ store, renderMarkdown, watcher }) {
        const add = async (v, file) => {
            const text = readFileSync(path.join(rootOf(v), "docs", file), "utf8");
            const title = text.match(/^# (.+)$/m)?.[1].replaceAll("`", "") ?? file;
            const intro = text.slice(text.indexOf("\n", text.indexOf("# "))).trim().split("\n\n")[0];
            const rendered = await renderMarkdown(links(text, file, v));
            // A box of a task list has no name of its own.
            rendered.html = rendered.html.replace(/<input type="checkbox"( checked)?/g, (box, done) => `${box} aria-label="${done ? "Done" : "Not done"}"`);
            store.set({
                id: `${v.id}/${file}`,
                data: {
                    title, file, version: v.id, url: urlOf(v, file),
                    description: intro.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/[`*]/g, "").replace(/\s+/g, " ").slice(0, 160),
                },
                rendered,
            });
        };
        store.clear();
        for (const v of versions) for (const file of published) if (has(v, file)) await add(v, file);
        watcher?.add(path.join(REPO, "docs"));
        watcher?.on("change", (abs) => {
            const file = path.relative(path.join(REPO, "docs"), abs);
            if (published.has(file)) add(versions.find((v) => !v.tag), file);
        });
    },
};
