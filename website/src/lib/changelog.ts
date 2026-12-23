// Reads CHANGELOG.md for /changelog/: a version for each "## ", a group for
// each "### " below it. The summaries come from data/changelog.yaml.
import path from "node:path";
import type { CollectionEntry } from "astro:content";
import type { Loader } from "astro/loaders";
import { z } from "astro/zod";
import { REPOSITORY } from "../../site.config.ts";
import { CHANGELOG, PARTS, type Part, REPO, read, readSummaries } from "./data.ts";
import { must } from "./util.ts";
import { links, versions as docs } from "./docs.ts";
import { main } from "./guides.ts";
import { type Lang, ZH } from "./i18n.ts";

const LOG = path.join(REPO, "CHANGELOG.md"), SUMMARIES = path.join(REPO, CHANGELOG);

const Summary = z.partialRecord(z.enum(PARTS), z.string());
type Summary = z.infer<typeof Summary>;
/** A version, with the text of its groups and its summary as HTML. */
const Version = z.object({
    heading: z.string(), slug: z.string(), date: z.string().optional(), summary: z.object({ en: Summary.optional(), zh: Summary.optional() }),
    groups: z.array(z.object({ title: z.string(), count: z.number(), html: z.string() })),
});
type Version = z.infer<typeof Version>;

export function readLog() {
    const summaries = readSummaries();
    return read(LOG).split(/^## /m).slice(1).map((text) => {
        const [, heading = "", date] = must(text.match(/^(\S+)(?: \((.+?)\))?/), "CHANGELOG.md: the name of a version");
        const groups = text.split(/^### /m).slice(1).map((g) => {
            const [title = "", ...body] = g.split("\n");
            return { title, body: body.join("\n"), count: body.filter((l) => l.startsWith("- ")).length };
        });
        const summary = summaries.find((s) => s.heading === heading);
        return { heading, date, groups, summary, slug: summary?.slug ?? heading.toLowerCase() };
    }).filter((v) => v.groups.length);
}

export const changelogLoader = {
    name: "platypus-changelog",
    schema: Version,
    async load({ store, parseData, renderMarkdown, watcher }) {
        const fill = async () => {
            store.clear();
            for (const v of readLog()) {
                // Links lead to the docs of the same version.
                const doc = docs.find((d) => d.tag === v.heading) ?? main;
                const html = async (text: string) => (await renderMarkdown(links(text, "../CHANGELOG.md", doc))).html;
                const summary: Version["summary"] = {};
                for (const lang of ["en", "zh"] as const) for (const part of PARTS) {
                    const items = v.summary?.[lang]?.[part];
                    if (items) (summary[lang] ??= {})[part] = await html(items.map((i) => `- ${i}\n`).join(""));
                }
                const groups: Version["groups"] = [];
                for (const g of v.groups) groups.push({ title: g.title, count: g.count, html: await html(g.body) });
                const data: Version = { heading: v.heading, slug: v.slug, date: v.date, summary, groups };
                store.set({ id: v.heading, data: await parseData({ id: v.heading, data }) });
            }
        };
        await fill();
        watcher?.add([LOG, SUMMARIES]);
        watcher?.on("change", (file) => { if (file === LOG || file === SUMMARIES) fill(); });
    },
} satisfies Loader;

/** An Atom feed of the released versions, with their summaries. */
export function feed(entries: CollectionEntry<"changelog">[], lang: Lang, site: string) {
    const zh = lang === ZH, page = `${site}${zh ? "/zh" : ""}/changelog/`;
    const esc = (s: string) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");
    const released = entries.map((e) => e.data).filter((v) => v.date);
    const names: Partial<Record<Part, string>> = zh ? { upgrade: "升级时要做的事", breaking: "不兼容的改动" } : { upgrade: "When you upgrade", breaking: "Breaking changes" };
    const text = ({ summary }: Version) => {
        const own = summary[zh ? "zh" : "en"] ?? {};
        return PARTS.map((part) => (own[part] && names[part] ? `<h2>${names[part]}</h2>` : "") + (own[part] ?? "")).join("").replace(/href="\/(?!\/)/g, `href="${site}/`);
    };
    return `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xml:lang="${lang}">
  <title>${zh ? "Platypus 更新日志" : "Platypus changelog"}</title>
  <id>${page}</id>
  <link href="${page}" />
  <link rel="self" href="${page}atom.xml" />
  <updated>${must(released[0], "a released version").date}T00:00:00Z</updated>
  <author><name>Platypus</name><uri>${REPOSITORY}</uri></author>
${released.map((v) => `  <entry>
    <title>${esc(v.heading)}</title>
    <id>${page}#${v.slug}</id>
    <link href="${page}#${v.slug}" />
    <updated>${v.date}T00:00:00Z</updated>
    <content type="html">${esc(text(v))}</content>
  </entry>`).join("\n")}
</feed>
`;
}
