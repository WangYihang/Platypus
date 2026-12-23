// Pages and docs link from the root ("/docs/…"). This puts the path of the
// site in front, so that nothing else has to know where it is served. On a
// Chinese page a link leads to the Chinese version of its page, or is marked
// when there is only an English one. Links that name their language themselves
// stay as they are.
import { BASE } from "../site.config.mjs";
import { ZH, inLang, isTranslated, langOf } from "./lib/i18n.mjs";

const inBase = (url) => url === BASE || url.startsWith(`${BASE}/`);

const toChinese = (html) => html.replace(/<a\s(?:[^>]*\s)?href="(\/(?!zh\/)[^"#?]*)[^>]*>[\s\S]*?<\/a>/g, (link, url) =>
    / hreflang=/.test(link) ? link
    : isTranslated(url) ? link.replace(`href="${url}`, `href="${inLang(ZH, url)}`)
    : link.replace("<a ", '<a hreflang="en" ').replace(/<\/a>$/, '<span class="english" data-pagefind-ignore>英文</span></a>'));

export async function onRequest({ url }, next) {
    const page = await next();
    if (!page.headers.get("content-type")?.includes("text/html")) return page;
    const text = await page.text();
    const html = (langOf(url.pathname.slice(BASE.length)) === "en" ? text : toChinese(text)).replace(/<(?:a|img|link|script|source)\s[^>]*>/g, (tag) =>
        tag.replace(/(\s(?:href|src)=")(\/(?!\/)[^"]*)/g, (all, start, url) => (inBase(url) ? all : start + BASE + url)));
    return new Response(html, page);
}
