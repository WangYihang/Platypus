// Reads CHANGELOG.md for /changelog/: a version for each "## ", a group for
// each "### " below it. The summaries come from data/changelog.yaml.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { REPOSITORY } from "../../site.config.mjs";
import { ZH } from "./i18n.mjs";
import { links, versions as docs } from "./docs.mjs";

export const LOG = path.resolve(process.cwd(), "../CHANGELOG.md");
const SUMMARIES = path.join(process.cwd(), "data/changelog.yaml");

export function readLog() {
    const summaries = load(readFileSync(SUMMARIES, "utf8")).versions;
    return readFileSync(LOG, "utf8").split(/^## /m).slice(1).map((text) => {
        const [, heading, date] = text.match(/^(\S+)(?: \((.+?)\))?/);
        const groups = text.split(/^### /m).slice(1).map((g) => {
            const [title, ...body] = g.split("\n");
            return { title, body: body.join("\n"), count: body.filter((l) => l.startsWith("- ")).length };
        });
        const summary = summaries.find((s) => s.heading === heading);
        return { heading, date, groups, summary, slug: summary?.slug ?? heading.toLowerCase() };
    }).filter((v) => v.groups.length);
}

export const changelogLoader = {
    name: "platypus-changelog",
    async load({ store, renderMarkdown, watcher }) {
        const fill = async () => {
            store.clear();
            for (const v of readLog()) {
                // Links lead to the docs of the same version.
                const doc = docs.find((d) => d.tag === v.heading) ?? docs.find((d) => !d.tag);
                const html = async (text) => (await renderMarkdown(links(text, "../CHANGELOG.md", doc))).html;
                const summary = {};
                for (const lang of ["en", "zh"]) for (const [part, items] of Object.entries(v.summary?.[lang] ?? {}))
                    (summary[lang] ??= {})[part] = await html(items.map((i) => `- ${i}\n`).join(""));
                const groups = [];
                for (const g of v.groups) groups.push({ title: g.title, count: g.count, html: await html(g.body) });
                store.set({ id: v.heading, data: { heading: v.heading, slug: v.slug, date: v.date, summary, groups } });
            }
        };
        await fill();
        watcher?.add([LOG, SUMMARIES]);
        watcher?.on("change", (file) => { if (file === LOG || file === SUMMARIES) fill(); });
    },
};

/** An Atom feed of the released versions, with their summaries. */
export function feed(entries, lang, site) {
    const zh = lang === ZH, page = `${site}${zh ? "/zh" : ""}/changelog/`;
    const esc = (s) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");
    const released = entries.map((e) => e.data).filter((v) => v.date);
    const names = zh ? { upgrade: "升级时要做的事", breaking: "不兼容的改动" } : { upgrade: "When you upgrade", breaking: "Breaking changes" };
    const text = (v) => Object.entries(v.summary[zh ? "zh" : "en"] ?? {}).map(([part, html]) => (names[part] ? `<h2>${names[part]}</h2>` : "") + html).join("")
        .replace(/href="\/(?!\/)/g, `href="${site}/`);
    return `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xml:lang="${lang}">
  <title>${zh ? "Platypus 更新日志" : "Platypus changelog"}</title>
  <id>${page}</id>
  <link href="${page}" />
  <link rel="self" href="${page}atom.xml" />
  <updated>${released[0].date}T00:00:00Z</updated>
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
