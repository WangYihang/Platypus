#!/usr/bin/env node
// Opens the built site in Chromium as visitors with different languages, and
// checks which language they get. Needs `playwright`, which is no dependency of
// this folder: NODE_PATH says where it is installed.
//
//   pnpm build && pnpm test:language
import assert from "node:assert/strict";
import { existsSync, readFileSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { BASE } from "../site.config.mjs";

const { chromium } = createRequire(import.meta.url)("playwright");
const DIST = path.resolve("dist");
const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".wasm": "application/wasm" };

// Serves a missing page the way Cloudflare does: the nearest 404.html above it.
const server = createServer((req, res) => {
    const url = decodeURIComponent(new URL(req.url, "http://x").pathname).slice(BASE.length);
    let file = path.join(DIST, url.endsWith("/") ? `${url}index.html` : url), status = 200;
    if (!file.startsWith(DIST) || !existsSync(file) || statSync(file).isDirectory()) {
        status = 404;
        file = path.join(DIST, "404.html");
        for (let dir = path.join(DIST, url); dir.startsWith(DIST); dir = path.dirname(dir)) if (existsSync(path.join(dir, "404.html"))) { file = path.join(dir, "404.html"); break; }
    }
    res.writeHead(status, { "content-type": TYPES[path.extname(file)] ?? "application/octet-stream" }).end(readFileSync(file));
}).listen(0);
await new Promise((r) => server.once("listening", r));
const origin = `http://localhost:${server.address().port}`, at = (url) => origin + BASE + url;
const browser = await chromium.launch();

// A visitor: the languages of the browser, and what else is special about it.
async function visit({ languages, storage = true, ...options }, steps) {
    const context = await browser.newContext({ locale: languages[0], ...options });
    await context.addInitScript(({ languages, storage }) => {
        Object.defineProperty(navigator, "languages", { get: () => languages });
        if (!storage) Object.defineProperty(window, "localStorage", { get() { throw new DOMException("denied", "SecurityError"); } });
    }, { languages, storage });
    const page = await context.newPage(), errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const is = async (url, what = "") => {
        // A page that would move on has done so by then.
        await page.waitForLoadState("load").catch(() => {});
        await page.waitForTimeout(150);
        assert.equal(page.url(), at(url), what);
        assert.equal(await page.evaluate(() => document.documentElement.style.visibility), "", "the page is visible");
    };
    const open = async (url) => { await page.goto(at(url)).catch((e) => { if (!/interrupted|ERR_ABORTED/.test(e.message)) throw e; }); };
    const button = () => page.locator("a.language").click();
    await steps({ context, page, is, open, button });
    assert.deepEqual(errors, []);
    await context.close();
}

const tests = {
    "Chinese browsers get the Chinese page": async () => {
        for (const languages of [["zh-CN", "zh"], ["zh-TW", "zh", "en-US"], ["zh-HK"], ["zh"], ["zh-Hans-CN"], ["fr-FR", "zh-CN", "en"]])
            await visit({ languages }, async ({ open, is }) => {
                await open("/"); await is("/zh/", languages.join());
                await open("/features/"); await is("/zh/features/", languages.join());
            });
    },
    "Other browsers keep the English page, and a Chinese one they open": async () => {
        for (const languages of [["en-US", "en"], ["de-DE", "de"], ["en-US", "zh-CN"], ["de-DE", "en", "zh"], []])
            await visit({ languages }, async ({ open, is }) => {
                await open("/quickstart/"); await is("/quickstart/", languages.join());
                await open("/zh/quickstart/"); await is("/zh/quickstart/", languages.join());
            });
    },
    "The query and the hash stay": () => visit({ languages: ["zh-CN"] }, async ({ open, is, button, page }) => {
        await open("/docs/install/?a=1#docker-compose"); await is("/zh/docs/install/?a=1#docker-compose");
        assert.equal(await page.locator("#docker-compose").isVisible(), true);
        await button(); await is("/docs/install/?a=1#docker-compose");
    }),
    // The docs of a release are never translated.
    "A page that exists in English only stays": () => visit({ languages: ["zh-CN"] }, async ({ open, is }) => { await open("/docs/v2.0.0-rc.1/configuration/"); await is("/docs/v2.0.0-rc.1/configuration/"); }),
    "English chosen in a Chinese browser": () => visit({ languages: ["zh-CN"] }, async ({ open, is, button, page }) => {
        await open("/"); await is("/zh/");
        await button(); await is("/");
        await page.locator(".tabs a").nth(1).click(); await is("/features/");
        await page.reload(); await is("/features/");
        await open("/download/"); await is("/download/");
        await open("/zh/download/"); await is("/download/", "the choice also holds on a Chinese address");
    }),
    "Chinese chosen in an English browser": () => visit({ languages: ["en-US"] }, async ({ open, is, button, page }) => {
        await open("/"); await is("/");
        await button(); await is("/zh/");
        await page.locator(".tabs a").nth(1).click(); await is("/zh/features/");
        await open("/download/"); await is("/zh/download/");
        await button(); await is("/download/");
        await open("/"); await is("/", "the last choice counts");
    }),
    "Back shows what was there": () => visit({ languages: ["zh-CN"] }, async ({ open, is, button, page }) => {
        await open("/docs/v2.0.0-rc.1/configuration/");
        await page.evaluate(() => { location.href = document.querySelector(".brand").href; });
        await page.waitForURL(at("/zh/")); await is("/zh/");
        await page.goBack(); await is("/docs/v2.0.0-rc.1/configuration/", "one step, not trapped by the page that moved on");
        await page.goForward(); await is("/zh/");
        await button(); await is("/");
        await page.goBack(); await is("/zh/");
        await page.goForward(); await is("/");
    }),
    "The button in a new tab": () => visit({ languages: ["zh-CN"] }, async ({ context, open, is, page }) => {
        await open("/"); await is("/zh/");
        const [tab] = await Promise.all([context.waitForEvent("page"), page.locator("a.language").click({ button: "middle" })]);
        await tab.waitForLoadState(); await tab.waitForTimeout(150);
        assert.equal(tab.url(), at("/"));
        await tab.locator(".tabs a").nth(1).click(); await tab.waitForLoadState(); await tab.waitForTimeout(150);
        assert.equal(tab.url(), at("/features/"));
    }),
    "The keyboard": () => visit({ languages: ["en-US"] }, async ({ open, is, page }) => {
        await open("/try/"); await page.locator("a.language").focus(); await page.keyboard.press("Enter"); await is("/zh/try/");
    }),
    "No storage: a click still counts": () => visit({ languages: ["zh-CN"], storage: false }, async ({ open, is, button, page }) => {
        await open("/"); await is("/zh/");
        await button(); await is("/");
        await page.reload(); await is("/");
        await button(); await is("/zh/");
        await page.goBack(); await is("/");
    }),
    "No JavaScript: every address keeps its page": () => visit({ languages: ["zh-CN"], javaScriptEnabled: false }, async ({ page }) => {
        await page.goto(at("/")); await page.waitForTimeout(200); assert.equal(page.url(), at("/"));
        await page.locator("a.language").click(); assert.equal(page.url(), at("/zh/"));
        await page.locator("a.language").click(); assert.equal(page.url(), at("/"));
    }),
    "Search engines: every address keeps its page": () => visit({ languages: ["zh-CN"], userAgent: "Mozilla/5.0 (compatible; Baiduspider-render/2.0; +http://www.baidu.com/search/spider.html)" }, async ({ open, is }) => { await open("/"); await is("/"); }),
    "Nothing English is painted on the way": () => visit({ languages: ["zh-CN"] }, async ({ page }) => {
        // The Chinese page takes a second. Until then the English one reports
        // what a visitor could see of it.
        const seen = new Set();
        page.on("console", (m) => { if (m.text().startsWith("seen ")) seen.add(m.text()); });
        await page.addInitScript(() => setInterval(() => console.log("seen", document.documentElement.lang, document.documentElement.style.visibility || "visible", performance.getEntriesByName("first-contentful-paint").length ? "painted" : "blank"), 20));
        await page.route("**/zh/", async (route) => { await new Promise((r) => setTimeout(r, 1000)); await route.continue(); });
        page.goto(at("/")).catch(() => {});
        await page.waitForURL(at("/zh/"));
        assert.deepEqual([...seen].filter((s) => s.startsWith("seen en")), ["seen en hidden blank"]);
    }),
    "An address that does not exist": () => visit({ languages: ["zh-CN"] }, async ({ open, is, button, page }) => {
        await open("/nothing/here/"); await is("/zh/nothing/here/");
        assert.equal(await page.locator("html").getAttribute("lang"), "zh-Hans");
        await button(); await is("/nothing/here/");
        assert.equal(await page.locator("html").getAttribute("lang"), "en");
    }),
    "Search on a Chinese page": () => visit({ languages: ["zh-CN"] }, async ({ open, is, page }) => {
        await open("/plugins/"); await is("/zh/plugins/");
        const search = async (words) => {
            await page.locator("dialog.search input").fill(words);
            await page.waitForTimeout(1000);
            return page.locator("dialog.search li a").evaluateAll((all) => all.map((a) => ({ url: a.getAttribute("href"), english: Boolean(a.querySelector(".english")) })));
        };
        await page.keyboard.press("/");
        // Words without spaces between them, and inside of a longer sentence.
        for (const [words, url] of [["磁盘用量", "/zh/plugins/disks/"], ["防火墙规则", "/zh/plugins/firewall/"], ["恢复备份", "/zh/changelog/"], ["反向代理", "/zh/docs/quickstart/"]])
            assert.ok((await search(words)).some((r) => r.url.startsWith(BASE + url)), `${words} finds ${url}`);
        const found = await search("Helm"), first = found.findIndex((r) => r.english);
        assert.ok(first > 0 && found.slice(first).every((r) => r.english), "Chinese pages first, then marked English ones");
        assert.ok(found.every((r) => r.english !== r.url.startsWith(`${BASE}/zh/`)));
        assert.ok(!found.some((r) => r.url.startsWith(`${BASE}/docs/install/`)), "a page that exists in Chinese is not listed in English");
    }),
    "Links between the languages are the same in both": async () => {
        await visit({ languages: ["en-US"], javaScriptEnabled: false }, async ({ page }) => {
            const read = async (url) => { await page.goto(at(url)); return page.locator("link[rel=canonical], link[rel=alternate][hreflang]").evaluateAll((all) => all.map((l) => [l.rel, l.hreflang, new URL(l.href).pathname].join(" "))); };
            const en = await read("/features/"), zh = await read("/zh/features/");
            assert.deepEqual(en, ["canonical  /features/", "alternate en /features/", "alternate zh-Hans /zh/features/", "alternate x-default /features/"].map((l) => l.replace(" /", ` ${BASE}/`)));
            assert.deepEqual(zh, [`canonical  ${BASE}/zh/features/`, ...en.slice(1)]);
        });
    },
};

let failed = 0;
for (const [name, test] of Object.entries(tests)) {
    try { await test(); console.log(`ok    ${name}`); } catch (e) { failed++; console.error(`FAIL  ${name}\n      ${e.message.replaceAll("\n", "\n      ")}`); }
}
await browser.close();
server.close();
console.log(`${Object.keys(tests).length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
