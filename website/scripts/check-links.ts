#!/usr/bin/env node
// Checks the built site: every internal link and anchor leads somewhere, every
// image has a text, and nothing is loaded from another domain but the films and
// their player, from exactly the two addresses in site.config.ts. Links to other
// sites are not requested, so that a build does not depend on them.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { BLOG, readPosts } from "../src/lib/blog.ts";
import { REPO, WEB } from "../src/lib/data.ts";
import { slugOf } from "../../desktop/frontend/src/lib/guideText.ts";
import { outdatedSince, translatedIn, versions } from "../src/lib/guides.ts";
import { BASE, MEDIA, PLAYER, REPOSITORY, SITE } from "../site.config.ts";

const DIST = path.join(WEB, "dist");
const files = readdirSync(DIST, { recursive: true, encoding: "utf8" });
const read = (f: string) => readFileSync(path.join(DIST, f), "utf8");
const pages = files.filter((f) => f.endsWith(".html"));
if (!pages.length) { console.error("nothing is built yet: run pnpm build first"); process.exit(1); }
const ids = new Map<string, Set<string>>();
const idsOf = (f: string) => {
    const found = ids.get(f) ?? new Set([...read(f).matchAll(/\sid="([^"]+)"/g)].flatMap((m) => m[1] ?? []));
    ids.set(f, found);
    return found;
};
const wrong = new Set<string>();
// Headings move in the English while a translated guide stays behind, so a link
// to a heading from or to such a guide is no reason to stop.
const old = new Set(versions.flatMap((v) => translatedIn(v).filter((f) => outdatedSince(f, v)).map((f) => `zh/${v.path}/${slugOf(f)}/index.html`))), notes = new Set<string>();
let links = 0;

// Old addresses lead to a file on GitHub. The files of a release are where
// scripts/prepare.ts puts them.
const moved = new Set<string>();
for (const line of read("_redirects").split("\n").filter((l) => l && !l.startsWith("#"))) {
    const [from = "", to = ""] = line.split(" ");
    moved.add(from);
    if (existsSync(path.join(DIST, from))) wrong.add(`_redirects: ${from} is a page`);
    const v = versions.find((v) => to.startsWith(`${REPOSITORY}/blob/${v.tag ?? v.id}/`));
    const file = v && to.slice(`${REPOSITORY}/blob/${v.tag ?? v.id}/`.length);
    if (!file || !existsSync(path.join(v.tag ? path.join(WEB, ".versions", v.tag) : REPO, file))) wrong.add(`_redirects: ${from} leads to ${to}, which does not exist`);
}

for (const page of pages) {
    const html = read(page);
    const base = new URL(`${BASE}/${page.replace(/index\.html$/, "")}`, SITE);
    // Every tag is read whole, so that one inside of an attribute is no tag.
    for (const [, tag = "", attrs = ""] of html.matchAll(/<([a-z][\w-]*)((?:"[^"]*"|[^">])*)>/g)) {
        if (!["a", "img", "script", "link", "source", "iframe", "video", "track"].includes(tag)) continue;
        const get = (n: string) => attrs.match(new RegExp(`\\s${n}="([^"]*)"`))?.[1]?.replaceAll("&amp;", "&");
        if (tag === "img" && get("alt") === undefined) wrong.add(`${page}: image without alt: ${get("src")}`);
        const refs = [get("href"), get("src"), ...(get("srcset") ?? "").split(",").map((s) => s.trim().split(/\s+/)[0])].flatMap((ref) => ref || []);
        for (const ref of refs) {
            if (/^(mailto|data):/.test(ref)) continue;
            const url = new URL(ref, base);
            if (url.origin !== new URL(SITE).origin) {
                if ((tag === "script" && ref === PLAYER) || (tag === "video" && ref.startsWith(`${MEDIA}/`))) continue;
                if (tag !== "a" && get("rel") !== "canonical") wrong.add(`${page}: loads ${ref}`);
                continue;
            }
            links++;
            if (!url.pathname.startsWith(`${BASE}/`)) { wrong.add(`${page}: ${ref} is outside of ${BASE}/`); continue; }
            if (moved.has(url.pathname.slice(BASE.length))) continue;
            let file = decodeURIComponent(url.pathname).slice(BASE.length + 1);
            if (file === "" || file.endsWith("/")) file += "index.html";
            const full = path.join(DIST, file);
            if (!existsSync(full) || statSync(full).isDirectory()) wrong.add(`${page}: ${ref} does not exist`);
            else if (url.hash.length > 1 && file.endsWith(".html") && !idsOf(file).has(decodeURIComponent(url.hash.slice(1)))) (old.has(page) || old.has(file) ? notes : wrong).add(`${page}: ${ref} has no such heading`);
        }
    }
}
for (const f of files.filter((f) => f.endsWith(".css"))) for (const [, u] of read(f).matchAll(/url\(["']?(https?:[^)"']+|\/\/[^)"']+)/g)) wrong.add(`${f}: loads ${u}`);

// The blog is the list, the feed and the published posts, or nothing at all.
const posts = readPosts(BLOG, false).map((p) => `${p.data.url.slice(1)}index.html`);
const blog = posts.length ? ["", "zh/"].flatMap((l) => [`${l}blog/index.html`, `${l}blog/atom.xml`]).concat(posts) : [];
const built = files.filter((f) => /^(zh\/)?blog\/.*\.\w+$/.test(f));
for (const f of blog) if (!built.includes(f)) wrong.add(`${f}: is not built`);
for (const f of built) if (!blog.includes(f)) wrong.add(`${f}: belongs to no published post`);

if (wrong.size) { console.error([...wrong].join("\n")); process.exit(1); }
console.log(`links: ${pages.length} pages, ${links} internal links, none broken, nothing from other domains but the films and their player`);
for (const n of notes) console.log(`  outdated translation: ${n}`);
