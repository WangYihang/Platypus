// Pages and docs link from the root ("/docs/…"). This puts the path of the
// site in front, so that nothing else has to know where it is served.
import { BASE } from "../site.config.mjs";

const inBase = (url) => url === BASE || url.startsWith(`${BASE}/`);

export async function onRequest(_, next) {
    const page = await next();
    if (!BASE || !page.headers.get("content-type")?.includes("text/html")) return page;
    const html = (await page.text()).replace(/<(?:a|img|link|script|source)\s[^>]*>/g, (tag) =>
        tag.replace(/(\s(?:href|src)=")(\/(?!\/)[^"]*)/g, (all, start, url) => (inBase(url) ? all : start + BASE + url)));
    return new Response(html, page);
}
