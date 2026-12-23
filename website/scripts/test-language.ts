#!/usr/bin/env node
// Opens the built site in Chromium as visitors with different languages, and
// checks which language they get, and that the language button keeps their place
// in the page. Needs `playwright`, which is no dependency of
// this folder, only its types are: NODE_PATH says where it is installed.
//
//   pnpm build && pnpm test:language
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import type { BrowserContextOptions, BrowserType, Page } from "playwright-core";
import { BASE } from "../site.config.ts";
import { reason } from "../src/lib/util.ts";

const { chromium }: { chromium: BrowserType } = createRequire(import.meta.url)("playwright");
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".wasm": "application/wasm" };

// A page of the site with a text of its own, in both languages, so that no test
// depends on what a guide says. The Chinese text is shorter, as it is in guides.
const TEST = "/test-language/";
const testPage = (zh: string) => {
    const sections = [1, 2, 3, 4, 5, 6].map((n) => `<h2 id="s${n}">${zh ? `第 ${n} 节` : `Section ${n}`}</h2><p style="height: ${(zh ? 300 : 500) + 50 * n}px"></p>`);
    return readFileSync(path.resolve(`dist${zh}/features/index.html`), "utf8").replace(/(<main[^>]*>).*(<\/main>)/s, `$1<h1>Test</h1>${sections.join("")}$2`);
};

const server = createServer((req, res) => {
    const url = decodeURIComponent(new URL(req.url ?? "/", "http://x").pathname).slice(BASE.length);
    const file = path.resolve(`dist${url.endsWith("/") ? `${url}index.html` : url}`), test = url.endsWith(TEST);
    if (!test && !existsSync(file)) { res.writeHead(404).end(); return; }
    res.writeHead(200, { "content-type": TYPES[path.extname(file)] ?? "application/octet-stream" }).end(test ? testPage(url.slice(0, -TEST.length)) : readFileSync(file));
}).listen(0);
await new Promise<void>((r) => server.once("listening", r));
const address = server.address();
const at = (url: string) => `http://localhost:${typeof address === "object" ? address?.port : ""}${BASE}${url}`;
const browser = await chromium.launch();

interface Visit { page: Page; is: (url: string) => Promise<void>; open: (url: string) => Promise<void> }
async function visit(options: BrowserContextOptions, steps: (visit: Visit) => Promise<void>) {
    const context = await browser.newContext(options), page = await context.newPage(), errors: string[] = [];
    page.setDefaultTimeout(15_000);
    page.on("pageerror", (e) => errors.push(e.message));
    // The page has this address, and stays: one that moves on is hidden until it is gone.
    const is = (url: string) => page.waitForFunction((url) => location.href === url && document.readyState === "complete" && !document.documentElement.style.visibility, at(url))
        .then(() => {}, () => assert.fail(`${options.locale}: at ${page.url()} instead of ${url}`));
    // A page that moves on interrupts goto().
    const open = async (url: string) => { await page.goto(at(url)).catch((e: unknown) => { if (!/interrupted|ERR_ABORTED/.test(reason(e))) throw e; }); };
    try { await steps({ page, is, open }); assert.deepEqual(errors, []); } finally { await context.close(); }
}

const tests: Record<string, () => Promise<void>> = {
    "A Chinese browser gets the Chinese page, with the query and the hash": async () => {
        for (const locale of ["zh-CN", "zh-TW"])
            await visit({ locale }, async ({ open, is }) => {
                await open("/"); await is("/zh/");
                await open(`${TEST}?a=1#s3`); await is(`/zh${TEST}?a=1#s3`);
            });
    },
    "Another browser gets the page of the address": async () => {
        for (const locale of ["en-US", "de-DE"])
            await visit({ locale }, async ({ open, is }) => {
                await open("/"); await is("/");
                await open(`/zh${TEST}?a=1#s3`); await is(`/zh${TEST}?a=1#s3`);
            });
    },
    "The language chosen with the button is remembered": async () => {
        for (const [locale, first, then] of [["zh-CN", "/zh", ""], ["en-US", "", "/zh"]] as const)
            await visit({ locale }, async ({ page, open, is }) => {
                await open("/"); await is(`${first}/`);
                await page.locator("a.language").click(); await is(`${then}/`);
                await page.reload(); await is(`${then}/`);
                await open(`${first}/features/`); await is(`${then}/features/`);
            });
    },
    "Without JavaScript and for search engines every address keeps its page": async () => {
        await visit({ locale: "zh-CN", javaScriptEnabled: false }, async ({ page, open }) => {
            await open("/"); assert.equal(page.url(), at("/"));
            await page.locator("a.language").click(); await page.waitForURL(at("/zh/"));
            await page.locator("a.language").click(); await page.waitForURL(at("/"));
        });
        await visit({ locale: "zh-CN", userAgent: "Mozilla/5.0 (compatible; Baiduspider-render/2.0; +http://www.baidu.com/search/spider.html)" }, async ({ open, is }) => { await open("/"); await is("/"); });
    },
    "Both languages name the same addresses to search engines": () => visit({ javaScriptEnabled: false }, async ({ page, open }) => {
        for (const zh of ["", "/zh"]) {
            await open(`${zh}/features/`);
            const links = await page.locator("link[rel=canonical], link[rel=alternate][hreflang]").evaluateAll((all) => all.map((l) => `${l.getAttribute("hreflang") ?? "canonical"} ${new URL(l.getAttribute("href") ?? "").pathname}`));
            assert.deepEqual(links, [`canonical ${BASE}${zh}/features/`, `en ${BASE}/features/`, `zh-Hans ${BASE}/zh/features/`, `x-default ${BASE}/features/`]);
        }
    }),
    "The button keeps the section": async () => {
        for (const [from, to] of [["", "/zh"], ["/zh", ""]] as const)
            await visit({ locale: "en-US" }, async ({ page, open, is }) => {
                // The last heading above the lower edge of the header.
                const section = () => page.evaluate(() => [...document.querySelectorAll("#main h2")].findLast((h) => h.getBoundingClientRect().top <= document.querySelector(".site-header")!.getBoundingClientRect().bottom)?.id);
                await open(`${from}${TEST}?a=1#s2`); await is(`${from}${TEST}?a=1#s2`);
                await page.locator("#s4 + p").evaluate((e) => scrollTo({ top: scrollY + e.getBoundingClientRect().top, behavior: "instant" }));
                assert.equal(await section(), "s4");
                // Not click(), which may scroll the page first.
                await page.locator("a.language").dispatchEvent("click"); await is(`${to}${TEST}?a=1#s2`);
                assert.equal(await section(), "s4", `${from || "/en"}: the section`);
            });
    },
    "Back returns to the page before": () => visit({ locale: "zh-CN" }, async ({ page, open, is }) => {
        await open("/zh/features/"); await is("/zh/features/");
        // An English address that moves on is no step of its own.
        await page.evaluate((url) => { location.href = url; }, at("/")); await is("/zh/");
        await page.goBack(); await is("/zh/features/");
        await page.locator("a.language").click(); await is("/features/");
        await page.goBack(); await is("/zh/features/");
    }),
    "Search on a Chinese page": () => visit({ locale: "zh-CN" }, async ({ page, open, is }) => {
        await open("/zh/platforms/"); await is("/zh/platforms/");
        const title = await page.locator("h1").innerText(), input = page.locator("dialog.search input"), result = page.locator("dialog.search li a");
        assert.match(title, /\p{Script=Han}{2}/u);
        await page.keyboard.press("/");
        await input.fill(title);
        await page.locator(`dialog.search li a[href^="${BASE}/zh/platforms/"]`).waitFor();
        // A word that is on pages of both languages.
        await input.fill("Platypus");
        await result.locator("mark", { hasText: "Platypus" }).first().waitFor();
        const languages = await result.evaluateAll((all, zh) => all.map((a) => (a.getAttribute("href")?.startsWith(zh) ? "zh" : "en")).join(" "), `${BASE}/zh/`);
        assert.match(languages, /^zh( zh)*( en)*$/, "Chinese pages first");
    }),
};

let failed = 0;
for (const [name, test] of Object.entries(tests)) {
    try { await test(); console.log(`ok    ${name}`); } catch (e) { failed++; console.error(`FAIL  ${name}\n      ${reason(e).replaceAll("\n", "\n      ")}`); }
}
await browser.close();
server.close();
console.log(`${Object.keys(tests).length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
