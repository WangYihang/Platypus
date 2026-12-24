// The posts of /blog/: blog/<slug>.md in English and blog/zh/<slug>.md in
// Chinese. A draft is only shown by "pnpm dev".
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import type { Loader } from "astro/loaders";
import type { MarkdownHeading } from "astro";
import { z } from "astro/zod";
import { WEB, parseYaml, read } from "./data.ts";
import { joined } from "../../../desktop/frontend/src/lib/guideText.ts";
import { links, sameIds } from "./docs.ts";
import { main } from "./guides.ts";
import { type Lang, ZH, inLang } from "./i18n.ts";
import { must, unique } from "./util.ts";

export const BLOG = path.join(WEB, "blog");
const FOLDERS: [Lang, folder: string][] = [["en", ""], [ZH, "zh"]];

const FrontMatter = z.strictObject({ title: z.string().min(1), description: z.string().nullish(), date: z.string().nullish(), author: z.string().optional(), draft: z.boolean().optional() });
const Post = z.object({ slug: z.string(), lang: z.enum(["en", ZH]), url: z.string(), title: z.string(), description: z.string(), date: z.string(), author: z.string().optional(), draft: z.boolean() });
export type Post = z.infer<typeof Post>;

function readPost(folder: string, file: string, lang: Lang) {
    const slug = path.basename(file, ".md"), name = path.relative(folder, file), text = read(file);
    const [, front, body] = must(text.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/), `${name}: the front matter`);
    const { title, description, date, author, draft = false } = parseYaml(FrontMatter, front ?? "", name);
    const data: Post = { slug, lang, url: inLang(lang, `/blog/${slug}/`), title, description: description ?? "", date: date ?? "", author, draft };
    return { name, body: body ?? "", data };
}

/** The posts of a folder, the newest first and each in English before Chinese.
 *  Throws when a published one is not complete. */
export function readPosts(folder: string, drafts: boolean) {
    const files = FOLDERS.flatMap(([, sub]) => { const dir = path.join(folder, sub); return existsSync(dir) ? readdirSync(dir).filter((f) => f.endsWith(".md")) : []; });
    const wrong: string[] = [];
    const posts = unique(files).map((file) => {
        const post = FOLDERS.map(([lang, sub]) => ({ lang, file: path.join(folder, sub, file) })).filter((p) => existsSync(p.file)).map((p) => readPost(folder, p.file, p.lang));
        if (post.every((p) => p.data.draft)) return drafts ? post : [];
        if (!/^[a-z0-9-]+\.md$/.test(file)) wrong.push(`${file}: the name may have small letters, digits and hyphens only`);
        for (const [lang, sub] of FOLDERS) if (!post.some((p) => p.data.lang === lang)) wrong.push(`${path.join(sub, file)} is missing: a published post needs both languages`);
        for (const { name, data } of post) {
            if (data.draft) wrong.push(`${name}: still a draft, but the other language is published`);
            if (!data.description.trim()) wrong.push(`${name}: a published post needs a description`);
            if (!z.iso.date().safeParse(data.date).success) wrong.push(`${name}: a published post needs a date such as 2026-12-31, not "${data.date}"`);
        }
        if (unique(post.map((p) => p.data.date)).length > 1) wrong.push(`${file}: the languages have different dates`);
        return post;
    });
    if (wrong.length) throw new Error(`Blog:\n${wrong.join("\n")}`);
    const day = (post: (typeof posts)[number]) => post[0]?.data.date ?? "";
    return posts.sort((a, b) => day(b).localeCompare(day(a))).flat();
}

/** What this build or "pnpm dev" shows. */
export const shownPosts = () => readPosts(BLOG, import.meta.env.DEV);

export const blogLoader = {
    name: "platypus-blog",
    schema: Post,
    async load({ store, parseData, renderMarkdown, watcher }) {
        const fill = async () => {
            const english = new Map<string, MarkdownHeading[]>();
            store.clear();
            for (const { name, body, data } of shownPosts()) {
                const zh = data.lang === ZH, rendered = await renderMarkdown(links(zh ? joined(body) : body, `../website/blog/${name}`, main));
                const headings = rendered.metadata?.headings ?? [];
                if (zh) rendered.html = sameIds(rendered.html, headings, english.get(data.slug) ?? [], `/blog/${data.slug}/`);
                else english.set(data.slug, headings);
                store.set({ id: name, data: await parseData({ id: name, data }), rendered });
            }
        };
        await fill();
        watcher?.add(BLOG);
        for (const event of ["add", "change", "unlink"]) watcher?.on(event, (file: string) => { if (file.startsWith(BLOG + path.sep)) fill().catch(console.error); });
    },
} satisfies Loader;
