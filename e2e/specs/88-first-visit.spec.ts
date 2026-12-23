import { type Page, type Route, expect, test } from "@playwright/test";

import { fillLogin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";

// A first visit on a slow line: what comes early, and what waits (#562).
// The page is the built one, whose code comes in parts.
test.use({ baseURL: backendURL });

const HOSTS = "/projects/default/hosts";
const FONT = /\.woff2$/;

async function login(page: Page) {
    await page.goto("/login");
    await fillLogin(page, undefined, undefined, backendURL);
    await expect(page).toHaveURL(/\/projects/);
}

/** Holds back every request for url until the returned function is called. */
async function hold(page: Page, url: RegExp) {
    let release = () => {};
    const released = new Promise<void>((resolve) => (release = resolve));
    await page.route(url, async (route: Route) => {
        await released;
        // The page may have gone on without it.
        await route.continue().catch(() => undefined);
    });
    return release;
}

const geist = (page: Page) =>
    page.evaluate(() =>
        [...document.fonts]
            .filter((f) => f.status === "loaded")
            .map((f) => f.family.replaceAll('"', ""))
            .filter((family) => family === "Geist" || family === "Geist Mono")
            .sort(),
    );

for (const [what, search, asked] of [
    ["as it opens", "", { status: ["online", "offline", "rejected"], sort: ["hostname"] }],
    [
        "with a search, filters and an order",
        "?q=+vm+&status=online&status=offline&machine_type=vm&sort=last_seen&desc=true",
        { q: ["vm"], status: ["online", "offline"], machine_type: ["vm"], sort: ["last_seen"], desc: ["true"] },
    ],
    ["with an order no column has", "?sort=shoe_size", { status: ["online", "offline", "rejected"], sort: ["hostname"] }],
] as const) {
    test(`the host list ${what} is asked for once, before its page has its code`, async ({ page }) => {
        await login(page);
        const lists: URLSearchParams[] = [];
        page.on("request", (r) => {
            const url = new URL(r.url());
            if (/\/api\/v1\/projects\/[^/]+\/hosts$/.test(url.pathname)) lists.push(url.searchParams);
        });
        // The server tells of hosts that changed, and the page then rightly
        // asks again. Here it hears of none.
        await page.routeWebSocket(/\/notify/, () => {});
        const release = await hold(page, /\/assets\/HostsView-[^/]*\.js$/);
        await page.goto(HOSTS + search, { waitUntil: "commit" });
        await expect.poll(() => lists.length).toBe(1);
        for (const [name, values] of Object.entries(asked)) expect(lists[0].getAll(name)).toEqual(values);

        release();
        await expect(page.getByTestId("hosts-table")).toBeVisible();
        await page.waitForTimeout(1500); // time to ask again, which must not happen
        expect(lists).toHaveLength(1);
    });
}

test("the fonts wait for the page's data on a first visit, and come at once on the next", async ({ page, browserName }) => {
    test.skip(browserName !== "chromium", "the cache is cleared through Chromium's protocol");
    await login(page);
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Network.clearBrowserCache");
    const release = await hold(page, /\/hosts\?/);
    let fonts = 0;
    page.on("request", (r) => {
        if (FONT.test(r.url())) fonts++;
    });
    await page.goto(HOSTS);
    await expect(page.getByRole("heading", { name: "Hosts", level: 1 })).toBeVisible();
    await page.waitForTimeout(1500); // time to ask for fonts, which must not happen
    expect(fonts).toBe(0);
    release();
    await expect.poll(() => geist(page)).toEqual(["Geist", "Geist Mono"]);

    // Holding requests back switches the browser's cache off.
    await page.unrouteAll();
    await page.goto(HOSTS);
    await expect.poll(() => geist(page)).toEqual(["Geist", "Geist Mono"]);
    await page.goto(HOSTS);
    await expect.poll(() => geist(page)).toEqual(["Geist", "Geist Mono"]);
    const began = await page.evaluate(() => {
        const all = performance.getEntriesByType("resource");
        const first = (url: RegExp) => Math.min(...all.filter((r) => url.test(r.name)).map((r) => r.startTime));
        return { fonts: first(/\.woff2$/), hosts: first(/\/hosts\?/) };
    });
    expect(began.fonts).toBeLessThan(began.hosts);
});

for (const width of [1440, 390]) {
    test(`the change of font moves no line of the host list at ${width} px`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await login(page);
        const release = await hold(page, FONT);
        await page.goto(HOSTS);
        await expect(page.getByTestId("hosts-table")).toBeVisible();
        await page.waitForLoadState("domcontentloaded");
        await page.waitForTimeout(1000); // whatever else moves lines is over by then
        const heights = () =>
            page.evaluate(() =>
                [...document.querySelectorAll("header, main h1, [role=tab], [data-testid=hosts-table]")].map((e) => {
                    const { top, height } = e.getBoundingClientRect();
                    return [Math.round(top), Math.round(height)];
                }),
            );
        const before = await heights();
        expect(await geist(page)).toEqual([]);
        release();
        await expect.poll(() => geist(page)).toEqual(["Geist", "Geist Mono"]);
        expect(await heights()).toEqual(before);
    });
}

test("a terminal opened before its font measures its cells again when it is there", async ({ page }) => {
    await login(page);
    // Nothing on the page may be as wide as Geist Mono before it is there.
    await page.addInitScript(() => {
        const css = "@font-face { font-family: 'Geist Mono Fallback'; src: local('Liberation Sans'), local('Arial'); size-adjust: 180%; }";
        document.addEventListener("DOMContentLoaded", () => {
            const style = document.createElement("style");
            style.textContent = css;
            document.head.append(style);
        });
    });
    const release = await hold(page, FONT);
    await page.goto(`${HOSTS}/${BASELINE_HOST_ID}/info`);
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
    const rows = page.locator(".xterm-rows").first();
    await expect(rows).toContainText(/[#$]/);
    const columns = async (mark: string) => {
        await page.keyboard.type(`echo ${mark}$(stty size)x\n`);
        await expect(rows).toContainText(new RegExp(`${mark}\\d+ \\d+x`));
        return Number(new RegExp(`${mark}\\d+ (\\d+)x`).exec((await rows.textContent())!)![1]);
    };
    const wide = await columns("a=");
    release();
    await expect.poll(() => geist(page)).toEqual(["Geist", "Geist Mono"]);
    let right = 0;
    let tries = 0;
    await expect.poll(async () => (right = await columns(`b${tries++}=`))).toBeGreaterThan(wide);

    // As many as a terminal has that opens with the font there.
    await page.getByRole("button", { name: /^New terminal/ }).first().click();
    const second = page.locator(".xterm-rows:visible");
    await expect(second).toContainText(/[#$]/);
    await page.keyboard.type("echo c=$(stty size)x\n");
    await expect(second).toContainText(new RegExp(`c=\\d+ ${right}x`));
});
