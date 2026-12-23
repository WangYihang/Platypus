#!/usr/bin/env node
// Opens the built site in Chromium as visitors with different languages, and
// checks which language they get, and that the language button keeps their place
// in the page. Needs `playwright`, which is no dependency of
// this folder, only its types are: NODE_PATH says where it is installed.
//
//   pnpm build && pnpm test:language
import assert from "node:assert/strict";
import { existsSync, readFileSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import type { Browser, BrowserContext, BrowserContextOptions, BrowserType, Page } from "playwright-core";
import { BASE } from "../site.config.ts";
import { must, reason, unique } from "../src/lib/util.ts";

const { chromium }: { chromium: BrowserType } = createRequire(import.meta.url)("playwright");
const DIST = path.resolve("dist");
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".wasm": "application/wasm" };

// Serves a missing page the way Cloudflare does: the nearest 404.html above it.
const server = createServer((req, res) => {
    const url = decodeURIComponent(new URL(req.url ?? "/", "http://x").pathname).slice(BASE.length);
    let file = path.join(DIST, url.endsWith("/") ? `${url}index.html` : url), status = 200;
    if (!file.startsWith(DIST) || !existsSync(file) || statSync(file).isDirectory()) {
        status = 404;
        file = path.join(DIST, "404.html");
        for (let dir = path.join(DIST, url); dir.startsWith(DIST); dir = path.dirname(dir)) if (existsSync(path.join(dir, "404.html"))) { file = path.join(dir, "404.html"); break; }
    }
    res.writeHead(status, { "content-type": TYPES[path.extname(file)] ?? "application/octet-stream" }).end(readFileSync(file));
}).listen(0);
await new Promise<void>((r) => server.once("listening", r));
const address = server.address();
const origin = `http://localhost:${typeof address === "object" ? address?.port : ""}`, at = (url: string) => origin + BASE + url;
const browser: Browser = await chromium.launch();

// The test that watches the page being painted keeps what it saw here.
declare global { interface Window { seen: number[] } }

// A visitor: the languages of the browser, and what else is special about it.
interface Visitor extends Omit<BrowserContextOptions, "locale"> { languages: string[]; storage?: boolean }
interface Visit { context: BrowserContext; page: Page; is: (url: string, what?: string) => Promise<void>; open: (url: string) => Promise<void>; button: () => Promise<void> }
type Steps<V> = (visit: V) => Promise<void>;
async function visit({ languages, storage = true, ...options }: Visitor, steps: Steps<Visit>) {
    const context = await browser.newContext({ ...(languages[0] && { locale: languages[0] }), ...options });
    await context.addInitScript(({ languages, storage }) => {
        Object.defineProperty(navigator, "languages", { get: () => languages });
        if (!storage) for (const name of ["localStorage", "sessionStorage"]) Object.defineProperty(window, name, { get() { throw new DOMException("denied", "SecurityError"); } });
    }, { languages, storage });
    const page = await context.newPage(), errors: string[] = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const is = async (url: string, what = "") => {
        // A page that would move on has done so by then.
        await page.waitForLoadState("load").catch(() => {});
        await page.waitForTimeout(150);
        assert.equal(page.url(), at(url), what);
        assert.equal(await page.evaluate(() => document.documentElement.style.visibility), "", "the page is visible");
    };
    const open = async (url: string) => { await page.goto(at(url)).catch((e: unknown) => { if (!/interrupted|ERR_ABORTED/.test(reason(e))) throw e; }); };
    const button = () => page.locator("a.language").click();
    await steps({ context, page, is, open, button });
    assert.deepEqual(errors, []);
    await context.close();
}

// Where the reader is: the last heading above the lower edge of the
// header, its number, and its distance from there. Or the same of the heading
// with a number.
const place = (page: Page, number?: number) => page.evaluate((number) => {
    const edge = document.querySelector(".site-header")!.getBoundingClientRect().bottom, top = (e?: Element) => (e?.getBoundingClientRect().top ?? NaN) - edge;
    const all = [...document.querySelectorAll("#main :is(h1, h2, h3, h4)")].filter((h) => !h.closest("nav"));
    const section = number ?? all.findLastIndex((h) => h.checkVisibility() && top(h) <= 1);
    return { section, title: all[section]?.textContent, top: Math.round(top(all[section] ?? all[0])), y: Math.round(scrollY) };
}, number);
// Puts the reader so many pixels below the top of a block. The button is pressed
// with the mouse alone: Playwright's click() scrolls the page before it clicks.
const read = (page: Page, selector: string, below = 0) => page.locator(selector).first().evaluate((e, below) => scrollTo({ top: scrollY + e.getBoundingClientRect().top - document.querySelector(".site-header")!.getBoundingClientRect().bottom + below, behavior: "instant" }), below);
const press = async (page: Page) => {
    const { x, y, width, height } = must(await page.locator("a.language").boundingBox(), "the button"), old = page.url();
    await page.mouse.click(x + width / 2, y + height / 2);
    await page.waitForURL((url) => url.href !== old);
};
// Waits for the end of a smooth scroll to a hash.
const still = async (page: Page) => { for (let y = -1, now: number; (now = await page.evaluate(() => scrollY)) !== y; y = now) await page.waitForTimeout(250); };
// Good enough is the same section, and the text less than half a window away.
const near = async (page: Page, before: Awaited<ReturnType<typeof place>>, what: string) => {
    const after = await place(page), { top } = await place(page, before.section);
    assert.equal(after.section, before.section, `${what}: "${before.title}" became "${after.title}"`);
    assert.ok(Math.abs(top - before.top) < must(page.viewportSize(), "the window").height / 2, `${what}: ${before.top} became ${top}`);
};
const other = (url: string) => (url.startsWith("/zh/") ? url.slice(3) : `/zh${url}`);
// Runs the steps from English and from Chinese, on a screen and on a phone. What
// the button remembered is forgotten before a page is opened, so that it stays.
async function bothWays(steps: Steps<Visit & { zh: string; what: string }>) {
    for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 }])
        for (const zh of ["", "/zh"])
            await visit({ languages: ["en-US"], viewport }, (v) => steps({ ...v, zh, what: `${zh || "/en"} ${viewport.width}`,
                open: async (url: string) => { if (v.page.url() !== "about:blank") await v.page.evaluate(() => localStorage.clear()); await v.open(url); } }));
}

const tests: Record<string, () => Promise<void>> = {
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
        await page.evaluate(() => { location.href = document.querySelector<HTMLAnchorElement>(".brand")!.href; });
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
        const seen = new Set<string>();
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
    "The button keeps the section": () => bothWays(async ({ page, open, is, zh, what }) => {
        for (const [url, block, below] of [["/docs/alerts/", ".md h3 >> nth=6", 150], ["/docs/deploy-kubernetes/", ".md h2 >> nth=4", 300], ["/docs/hosts/", ".md h2 >> nth=4", -60], ["/docs/terminal/", ".md h2 >> nth=1", 40], ["/platforms/", "#main .features h2", 700], ["/features/", "#main h3 >> nth=4", 30]] as const) {
            await open(zh + url); await read(page, block, below);
            const before = await place(page);
            assert.ok(before.y > 300 && before.section > 0, `${what} ${url}: in the middle`);
            await press(page); await is(other(zh + url));
            await near(page, before, `${what} ${url}`);
        }
    }),
    "The button keeps the row of a long list": () => bothWays(async ({ page, open, is, zh, what }) => {
        await open(`${zh}/plugins/`); await read(page, ".list > li:nth-child(20)", -20);
        await press(page); await is(other(`${zh}/plugins/`));
        const top = await page.locator(".list > li:nth-child(20)").evaluate((e) => e.getBoundingClientRect().top - document.querySelector(".site-header")!.getBoundingClientRect().bottom);
        assert.ok(Math.abs(top - 20) < 150, `${what}: the row is ${top} below the header`);
    }),
    "The button at the top of a page": () => bothWays(async ({ page, open, is, zh, what }) => {
        await open(`${zh}/docs/alerts/`); await press(page); await is(other(`${zh}/docs/alerts/`));
        assert.equal((await place(page)).y, 0, what);
    }),
    "The button on an address with a hash": () => bothWays(async ({ page, open, is, zh, what }) => {
        // At the heading, and further down. The way to install that the hash names stays open.
        for (const [url, id] of [["/docs/hosts/", "bulk-tasks"], ["/docs/install/", "docker-compose"]] as const)
            for (const below of [undefined, 260]) {
                await open("/v1/"); await open(`${zh}${url}#${id}`); await is(`${zh}${url}#${id}`); await still(page);
                if (below) await read(page, `#${id}`, below);
                const before = await place(page);
                await press(page); await is(other(`${zh}${url}#${id}`));
                await still(page);
                assert.equal(await page.locator(`#${id}`).isVisible(), true);
                await near(page, before, `${what} ${url} ${below}`);
            }
    }),
    "Slow pictures and a hash do not move the reader": () => bothWays(async ({ page, open, is, zh, what }) => {
        await open(`${zh}/docs/hosts/#bulk-tasks`); await is(`${zh}/docs/hosts/#bulk-tasks`); await still(page);
        await read(page, ".md h2 >> nth=1", -100);
        const before = await place(page);
        await page.route("**/*.{png,webp,woff2}", async (route) => { await new Promise((r) => setTimeout(r, 900)); await route.continue(); });
        await press(page);
        for (const wait of [400, 1500]) { // Before and after the pictures.
            await page.waitForTimeout(wait);
            await near(page, before, `${what}, ${wait} ms`);
        }
        await is(other(`${zh}/docs/hosts/#bulk-tasks`));
    }),
    "Back and a reload after the button": () => bothWays(async ({ page, open, is, zh, what }) => {
        await open(`${zh}/docs/deploy-kubernetes/`); await read(page, ".md h2 >> nth=4", 100);
        // The browser itself goes back to the place, by a smooth scroll that ends about a second after loading.
        const { y } = await place(page), same = async (y: number, step: string) => {
            await page.waitForFunction((y) => Math.abs(scrollY - y) <= 40, y, { timeout: 10_000 }).catch(() => {});
            await still(page);
            const now = (await place(page)).y;
            assert.ok(Math.abs(now - y) <= 40, `${what}, ${step}: ${y} became ${now}`);
        };
        await press(page); await is(other(`${zh}/docs/deploy-kubernetes/`));
        await read(page, ".md h2 >> nth=1", 0);
        const there = (await place(page)).y;
        await page.goBack(); await is(`${zh}/docs/deploy-kubernetes/`); await same(y, "back");
        await page.goForward(); await is(other(`${zh}/docs/deploy-kubernetes/`)); await same(there, "forward");
        await page.reload(); await is(other(`${zh}/docs/deploy-kubernetes/`)); await same(there, "reload");
        // The place was for one click only.
        await open("/v1/"); await open(other(`${zh}/docs/deploy-kubernetes/`)); assert.equal((await place(page)).y, 0, `${what}: opened again`);
    }),
    "A translation with other headings opens at the top": () => bothWays(async ({ page, open, is, zh, what }) => {
        const url = other(`${zh}/docs/deploy-kubernetes/`);
        await page.route((u) => u.pathname === BASE + url, async (route) => {
            const response = await route.fetch();
            await route.fulfill({ response, body: (await response.text()).replace(/<h3 id.*?<\/h3>/s, "") });
        });
        await open(`${zh}/docs/deploy-kubernetes/`); await read(page, ".md h2 >> nth=5", 40); await press(page); await is(url);
        assert.equal((await place(page)).y, 0, what);
    }),
    "The page is in place when it is first seen": () => bothWays(async ({ page, open, is, zh, what }) => {
        // Reports every place that a visitor sees, while the font is slow.
        await page.addInitScript(() => {
            window.seen = [];
            const look = () => { if (document.body && document.documentElement.style.visibility !== "hidden") window.seen.push(Math.round(scrollY)); requestAnimationFrame(look); };
            requestAnimationFrame(look);
        });
        await open(`${zh}/docs/deploy-kubernetes/`); await read(page, ".md h2 >> nth=4", 100);
        await page.route("**/*.woff2", async (route) => { await new Promise((r) => setTimeout(r, 400)); await route.continue(); });
        await press(page); await is(other(`${zh}/docs/deploy-kubernetes/`)); await page.waitForTimeout(600);
        const seen = await page.evaluate(() => window.seen);
        assert.ok(seen.length > 5 && Math.min(...seen) > 300, `${what}: seen at ${unique(seen)}`);
    }),
    "A reader who scrolls on is not pulled back": () => bothWays(async ({ page, open, zh, what }) => {
        await open(`${zh}/docs/hosts/`); await read(page, ".md h2 >> nth=4", 100);
        // A picture holds up the end of loading.
        await page.route("**/*.{webp,png}", async (route) => { await new Promise((r) => setTimeout(r, 1200)); await route.continue().catch(() => {}); });
        await press(page); await page.waitForTimeout(300);
        await page.mouse.move(200, 500); await page.mouse.wheel(0, 900); await page.waitForTimeout(500);
        const { y } = await place(page);
        await page.waitForLoadState("load"); await page.waitForTimeout(300);
        assert.ok(Math.abs((await place(page)).y - y) < 200, `${what}: ${y} became ${(await place(page)).y}`);
    }),
    "The place without storage, and in a new tab": async () => {
        await visit({ languages: ["en-US"] }, async ({ context, page, open }) => {
            await open("/docs/deploy-kubernetes/"); await read(page, ".md h2 >> nth=4");
            const { x, y } = must(await page.locator("a.language").boundingBox(), "the button"), before = (await place(page)).y;
            const [tab] = await Promise.all([context.waitForEvent("page"), page.mouse.click(x + 5, y + 5, { button: "middle" })]);
            await tab.waitForLoadState(); await tab.waitForTimeout(150);
            assert.equal(tab.url(), at("/zh/docs/deploy-kubernetes/")); assert.equal((await place(tab)).y, 0);
            assert.equal((await place(page)).y, before);
        });
        await visit({ languages: ["en-US"], storage: false }, async ({ page, open, is }) => {
            await open("/docs/deploy-kubernetes/"); await read(page, ".md h2 >> nth=4");
            await press(page); await is("/zh/docs/deploy-kubernetes/"); assert.equal((await place(page)).y, 0);
        });
    },
    "Search on a Chinese page": () => visit({ languages: ["zh-CN"] }, async ({ open, is, page }) => {
        await open("/plugins/"); await is("/zh/plugins/");
        const search = async (words: string) => {
            await page.locator("dialog.search input").fill(words);
            await page.waitForTimeout(1000);
            return page.locator("dialog.search li a").evaluateAll((all) => all.map((a) => ({ url: a.getAttribute("href") ?? "", english: Boolean(a.querySelector(".english")) })));
        };
        await page.keyboard.press("/");
        // Words without spaces between them, and inside of a longer sentence.
        for (const [words, url] of [["磁盘用量", "/zh/plugins/disks/"], ["防火墙规则", "/zh/plugins/firewall/"], ["恢复备份", "/zh/changelog/"], ["反向代理", "/zh/docs/quickstart/"]] as const)
            assert.ok((await search(words)).some((r) => r.url.startsWith(BASE + url)), `${words} finds ${url}`);
        // A page may have no Chinese yet; today every one has.
        const found = await search("Helm"), chinese = found.filter((r) => !r.english).length;
        assert.ok(chinese > 0 && found.slice(chinese).every((r) => r.english), "Chinese pages first, then marked English ones");
        assert.ok(found.every((r) => r.english !== r.url.startsWith(`${BASE}/zh/`)));
        assert.ok(!found.some((r) => r.url.startsWith(`${BASE}/docs/install/`)), "a page that exists in Chinese is not listed in English");
    }),
    "Links between the languages are the same in both": async () => {
        await visit({ languages: ["en-US"], javaScriptEnabled: false }, async ({ page }) => {
            const read = async (url: string) => { await page.goto(at(url)); return page.locator("link[rel=canonical], link[rel=alternate][hreflang]").evaluateAll((all) => all.filter((l) => l instanceof HTMLLinkElement).map((l) => [l.rel, l.hreflang, new URL(l.href).pathname].join(" "))); };
            const en = await read("/features/"), zh = await read("/zh/features/");
            assert.deepEqual(en, ["canonical  /features/", "alternate en /features/", "alternate zh-Hans /zh/features/", "alternate x-default /features/"].map((l) => l.replace(" /", ` ${BASE}/`)));
            assert.deepEqual(zh, [`canonical  ${BASE}/zh/features/`, ...en.slice(1)]);
        });
    },
};

let failed = 0;
for (const [name, test] of Object.entries(tests)) {
    try { await test(); console.log(`ok    ${name}`); } catch (e) { failed++; console.error(`FAIL  ${name}\n      ${reason(e).replaceAll("\n", "\n      ")}`); }
}
await browser.close();
server.close();
console.log(`${Object.keys(tests).length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
