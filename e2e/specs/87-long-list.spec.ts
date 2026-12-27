import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// From about 200 rows on a list draws only the rows in view.
const HOSTS = 600;

async function openHosts(page: Page, loaded = HOSTS) {
    await fakeFleet(page, { more: HOSTS - 3 });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    await loadAll(page, loaded);
}

// By keyboard: below a long list the button moves while rows get their real
// height, and a click of a busy machine can miss it.
async function loadAll(page: Page, loaded: number) {
    for (let n = 100; n < loaded; n += 100) {
        const next = page.waitForResponse((r) => r.url().includes("/hosts?") && r.url().includes(`cursor=${n}`));
        await page.getByRole("button", { name: /^Load more/ }).press("Enter");
        await next;
        await expect(page.locator("[data-testid=load-more][aria-busy=true]")).toHaveCount(0);
    }
}

const table = (page: Page) => page.getByTestId("hosts-table");
const rows = (page: Page) => table(page).locator("tbody tr:not([aria-hidden])");
// What scrolls the list: the nearest element around it that can.
const scroller = (page: Page) =>
    table(page).evaluateHandle((e) => {
        let at: Element | null = e;
        while (at && getComputedStyle(at).overflowY !== "auto") at = at.parentElement;
        return at!;
    });
const scroll = async (page: Page, to: number) => (await scroller(page)).evaluate((e, y) => e.scrollTo(0, y), to);
const scrollTop = async (page: Page) => (await scroller(page)).evaluate((e) => e.scrollTop);
/** Where a row is in the window. */
const topOf = async (page: Page, name: string) => Math.round((await table(page).getByRole("link", { name, exact: true }).boundingBox())!.y);

test("draws the rows in view, wherever the page is scrolled to", async ({ page }) => {
    await openHosts(page);
    expect(await rows(page).count()).toBeLessThan(80);
    await expect(table(page).locator("table")).toHaveAttribute("aria-rowcount", String(HOSTS + 1));
    const widths = () => table(page).locator("thead th").evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().width)));
    await scroll(page, 0);
    await expect(rows(page).first()).toHaveAttribute("aria-rowindex", "2");
    // A longer value may still widen its column by a little.
    const places = [3000, 9000, 15_000, 1e6];
    const before = await widths();
    for (const at of places) {
        await scroll(page, at);
        // No gap where the rows should be.
        await expect
            .poll(() =>
                page.evaluate(() => {
                    const main = document.querySelector("main")!.getBoundingClientRect();
                    const at = document.elementFromPoint(main.left + main.width / 2, main.top + main.height / 2);
                    return !!at?.closest("tr:not([aria-hidden])");
                }),
            )
            .toBe(true);
    }
    await expect(rows(page).last()).toHaveAttribute("aria-rowindex", String(HOSTS + 1));
    (await widths()).forEach((w, i) => expect(Math.abs(w - before[i])).toBeLessThanOrEqual(10));
});

test("the row in view stays where it is when the list becomes long", async ({ page }) => {
    await openHosts(page, 200);
    await expect(rows(page)).toHaveCount(200);
    await page.getByRole("button", { name: /^Load more/ }).scrollIntoViewIfNeeded();
    const name = await rows(page).nth(195).getByRole("link").first().innerText();
    const before = await topOf(page, name);
    await page.getByRole("button", { name: /^Load more/ }).click();
    await expect.poll(() => rows(page).count()).toBeLessThan(80);
    expect(Math.abs((await topOf(page, name)) - before)).toBeLessThanOrEqual(2);
});

for (const shown of [100, 300]) {
    test(`more hosts come below the ${shown} shown`, async ({ page }) => {
        await openHosts(page, shown);
        const button = page.getByRole("button", { name: /^Load more/ });
        await button.scrollIntoViewIfNeeded();
        // Two hosts are not called node, and 099 or 299 is the first new one.
        const last = rows(page).filter({ has: page.getByRole("link", { name: `node-${String(shown - 2).padStart(3, "0")}`, exact: true }) });
        await expect(last).toBeInViewport();
        const [before, row] = [await scrollTop(page), (await last.boundingBox())!.height];
        await button.click();
        await expect(table(page).getByRole("link", { name: `node-${shown}`, exact: true })).toBeAttached();
        await expect(page.locator("[data-testid=load-more][aria-busy=true]")).toHaveCount(0);
        // The place is kept, but for rows that get their real height.
        await expect(last).toBeInViewport();
        expect(Math.abs((await scrollTop(page)) - before)).toBeLessThan(row);
    });
}

test("Tab goes on from the row that has the keyboard, also after scrolling away", async ({ page }) => {
    await openHosts(page);
    await scroll(page, 0);
    const box = (n: number) => table(page).locator(`tr[aria-rowindex="${n}"] [role=checkbox]`);
    await box(5).focus();
    await scroll(page, 15_000);
    await expect(box(360)).toBeInViewport();
    await expect(box(5)).toBeFocused();
    await page.keyboard.press("Space");
    await expect(page.getByTestId("selection-bar")).toContainText("1 selected");
    for (let i = 0; i < 12 && !(await box(6).evaluate((e) => e === document.activeElement)); i++) await page.keyboard.press("Tab");
    await expect(box(6)).toBeFocused();
    await expect(box(6)).toBeInViewport();
    // On through more rows than were ever drawn at once.
    const at = () => page.evaluate(() => Number(document.activeElement!.closest("tr")?.getAttribute("aria-rowindex")));
    for (let i = 0; i < 400 && (await at()) < 60; i++) await page.keyboard.press("Tab");
    expect(await at()).toBe(60);
});

test("selects all loaded rows, drawn or not", async ({ page }) => {
    await openHosts(page);
    await scroll(page, 0);
    await table(page).getByLabel("Select all loaded rows").click();
    await expect(page.getByTestId("selection-bar")).toContainText(`${HOSTS} selected`);
    await scroll(page, 9000);
    await expect(rows(page).nth(20).getByRole("checkbox")).toBeChecked();
});

test("taking the last tick back leaves the page where it is", async ({ page }) => {
    await openHosts(page, 200);
    const box = rows(page).nth(150).getByRole("checkbox");
    await box.click();
    await expect(page.getByTestId("selection-bar")).toBeVisible();
    await box.click();
    await expect(page.getByTestId("selection-bar")).toHaveCount(0);
    await expect(box).toBeInViewport();
});

test("the browser's search, select all and printing get every row", async ({ page }) => {
    await openHosts(page);
    await page.evaluate(() => window.dispatchEvent(new Event("beforeprint")));
    await expect(rows(page)).toHaveCount(HOSTS);
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    await expect.poll(() => rows(page).count()).toBeLessThan(80);

    // In a field it selects the field's text.
    await page.getByPlaceholder("Search name, OS or IP").press("ControlOrMeta+a");
    expect(await rows(page).count()).toBeLessThan(80);
    await page.locator("main").focus();
    await page.keyboard.press("ControlOrMeta+a");
    await expect(rows(page)).toHaveCount(HOSTS);
    expect((await page.evaluate(() => getSelection()!.getRangeAt(0).toString())).match(/node-\d+/g)!.length).toBeGreaterThanOrEqual(HOSTS - 3);


    // Another search draws only what is in view again.
    await page.getByPlaceholder("Search name, OS or IP").fill("node");
    await expect(page).toHaveURL(/q=node/);
    await loadAll(page, 300);
    await expect.poll(() => rows(page).count()).toBeLessThan(80);
    await page.keyboard.press("ControlOrMeta+f");
    await expect(rows(page)).toHaveCount(300);
});

test("the stacked rows of a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openHosts(page);
    const items = table(page).locator("li:not([aria-hidden])");
    expect(await items.count()).toBeLessThan(60);
    await scroll(page, 12_000);
    await expect(items.nth(12)).toBeInViewport();
    await expect(items.first()).toHaveAttribute("aria-setsize", String(HOSTS));
});

// Events of ten days, every one a sudo of its own user: none folds.
async function openTimeline(page: Page) {
    await fakeFleet(page);
    await page.route(/\/hosts\/[^/]+\/timeline\?/, async (route) => {
        const now = Date.now() * 1000;
        const events = Array.from({ length: 400 }, (_, i) => {
            const [at_us, user] = [now - i * 36 * 60 * 1e6, `user-${i}`];
            return {
                at_us, source: "logins", time: "occurred", clock: "host", text: user, user,
                login: { id: `l${i}`, kind: "sudo", user, ts_us: at_us, sources: ["journal"], target_user: "root", command: `/usr/bin/job-${i}`, success: true },
            };
        });
        await route.fulfill({ json: { events, sources: [], next_cursor: "", future: 0 } });
    });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-web/timeline");
    const list = page.getByTestId("host-timeline-table");
    await expect(list.locator("tr[data-index]").first()).toBeVisible();
    return list;
}

test("day headings and opened details, in a table that scrolls by itself", async ({ page }) => {
    await page.setViewportSize({ width: 800, height: 900 });
    const list = await openTimeline(page);
    const scrollTo = (y: number) =>
        list.evaluate((e, to) => {
            let at: Element | null = e.querySelector("tbody");
            while (at && getComputedStyle(at).overflowY !== "auto") at = at.parentElement;
            at!.scrollTo(0, to);
        }, y);
    const first = list.getByRole("button", { name: "Details" }).first();
    const lines = async () => Number(await list.locator("table").getAttribute("aria-rowcount"));
    const before = await lines();
    await first.click();
    await expect(first).toHaveAttribute("aria-expanded", "true");
    expect(await lines()).toBe(before + 1);
    await scrollTo(8000);
    await expect(first).not.toBeInViewport();
    await expect(list.locator("tr[data-index]").nth(15)).toBeInViewport();
    await scrollTo(1e6);
    await expect(list.locator("tr[data-index]").last()).toHaveAttribute("aria-rowindex", String(await lines()));
    await scrollTo(0);
    await expect(first).toBeInViewport();
    await expect(first).toHaveAttribute("aria-expanded", "true");
    // Every heading there is, in order.
    const days = new Set<string>();
    for (let y = 0; y < 20_000; y += 500) {
        await scrollTo(y);
        // The rows for the new place are drawn by the second frame.
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        for (const d of await list.locator("th[scope=rowgroup]").allInnerTexts()) days.add(d);
    }
    expect(days.size).toBeGreaterThanOrEqual(10);
});
