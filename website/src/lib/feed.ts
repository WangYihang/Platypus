// The Atom feeds of the changelog and the blog.
import { REPOSITORY, SITE } from "../../site.config.ts";
import type { Lang } from "./i18n.ts";
import { must } from "./util.ts";

/** An entry has its address and its day, such as "2026-07-31". */
interface Entry { title: string; url: string; date: string; html: string }

const esc = (s: string) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");

/** A feed for a page, such as "/zh/changelog/", which has it as atom.xml. The newest entry is the first. */
export function feed({ title, page, lang, entries }: { title: string; page: string; lang: Lang; entries: Entry[] }) {
    // A reader shows the text on its own, so links and pictures need the whole address.
    const whole = (html: string) => html.replace(/\b(href|src)="\/(?!\/)/g, `$1="${SITE}/`);
    return new Response(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xml:lang="${lang}">
  <title>${esc(title)}</title>
  <id>${SITE}${page}</id>
  <link href="${SITE}${page}" />
  <link rel="self" href="${SITE}${page}atom.xml" />
  <updated>${must(entries[0], `${title}: an entry`).date}T00:00:00Z</updated>
  <author><name>Platypus</name><uri>${REPOSITORY}</uri></author>
${entries.map((e) => `  <entry>
    <title>${esc(e.title)}</title>
    <id>${SITE}${e.url}</id>
    <link href="${SITE}${e.url}" />
    <updated>${e.date}T00:00:00Z</updated>
    <content type="html">${esc(whole(e.html))}</content>
  </entry>`).join("\n")}
</feed>
`, { headers: { "Content-Type": "application/atom+xml" } });
}
