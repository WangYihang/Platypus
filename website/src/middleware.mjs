// Pages and docs link from the root ("/docs/…"). This puts the path of the
// site in front, so that nothing else has to know where it is served. On a
// Chinese page it also marks the links to pages that exist in English only,
// unless they name their language themselves.
import { BASE } from "../site.config.mjs";
import { langOf } from "./lib/i18n.mjs";

const inBase = (url) => url === BASE || url.startsWith(`${BASE}/`);

const markEnglish = (html) => html.replace(/<a\s([^>]*\shref|href)="\/(?!zh\/)[^>]*>[\s\S]*?<\/a>/g, (link) =>
    / hreflang=/.test(link) ? link : link.replace("<a ", '<a hreflang="en" ').replace(/<\/a>$/, '<span class="english">英文</span></a>'));

export async function onRequest({ url }, next) {
    const page = await next();
    if (!page.headers.get("content-type")?.includes("text/html")) return page;
    const text = await page.text();
    const html = (langOf(url.pathname.slice(BASE.length)) === "en" ? text : markEnglish(text)).replace(/<(?:a|img|link|script|source)\s[^>]*>/g, (tag) =>
        tag.replace(/(\s(?:href|src)=")(\/(?!\/)[^"]*)/g, (all, start, url) => (inBase(url) ? all : start + BASE + url)));
    return new Response(html, page);
}
