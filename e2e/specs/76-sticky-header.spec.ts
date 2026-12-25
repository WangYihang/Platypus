import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// A table's header stays at the very top of what scrolls the table, with
// no row above it or showing through it.

const P = "/projects/default";

// fakeServices answers list_units with services, whose names are long.
async function fakeServices(page: Page, nameLength: number) {
    const units = Array.from({ length: 80 }, (_, i) => ({
        name: `unit-${String(i).padStart(3, "0")}`.padEnd(nameLength, "x"),
        load: "loaded",
        active: "active",
        sub: "running",
        description: `Unit ${i}`,
    }));
    const payload = Buffer.from(JSON.stringify({ units })).toString("base64");
    await page.route(/\/agents\/bulk\/plugin_call/, (route) => route.fulfill({ json: { results: [{ agent_id: "a", ok: true, payload }] } }));
}

// expectFlush scrolls the visible table and measures its header against
// what scrolls it.
async function expectFlush(page: Page) {
    const header = page.locator("thead:visible").first();
    await expect(header).toBeVisible();
    // Not a round number of rows.
    const at = await header.evaluate((el) => {
        let s = el.parentElement!;
        while (s.scrollHeight <= s.clientHeight + 1 || !/auto|scroll/.test(getComputedStyle(s).overflowY)) s = s.parentElement!;
        s.scrollTop = 611;
        const top = s.getBoundingClientRect().top + s.clientTop;
        const { top: y, bottom, left } = el.getBoundingClientRect();
        const under = (dy: number) => !!document.elementFromPoint(left + 60, dy)?.closest("thead");
        return { scrolled: s.scrollTop, offset: y - top, covers: under(top + 1) && under(bottom - 1) };
    });
    expect(at.scrolled).toBe(611);
    expect(Math.abs(at.offset)).toBeLessThan(1);
    expect(at.covers).toBe(true);
    await expect(header).toHaveCSS("box-shadow", /0px 1px 0px 0px/);
}

test("on a host's view, which keeps its scroll position", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page);
    await fakeServices(page, 8);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/services`);
    await expect(page.getByTestId("services-table").locator("tbody > tr").first()).toContainText("unit-000");
    await expectFlush(page);

    const nav = page.getByRole("navigation", { name: "Host views" });
    const scrolled = () => page.getByTestId("services-table").evaluate((el) => el.closest(".overflow-auto")!.scrollTop);
    await nav.getByRole("link", { name: "SSH", exact: true }).click();
    await expect(page.getByTestId("host-view-body-services")).toBeHidden();
    await nav.getByRole("link", { name: "Services" }).click();
    await expect.poll(scrolled).toBe(611);
});

test("in a table wider than the page, which scrolls by itself", async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 700 });
    await fakeFleet(page);
    await fakeServices(page, 200);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/services`);
    const table = page.locator("[data-slot=table-container].overflow-auto");
    await expect(table).toBeVisible();
    // The failed services are above it.
    await table.evaluate((el) => el.scrollIntoView());
    await expectFlush(page);
});

test("on a page of the project", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page, { more: 120 });
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts`);
    await expect(page.locator("tbody > tr").nth(40)).toBeAttached();
    await expectFlush(page);
});

test("in the file browser", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page);
    const entries = Array.from({ length: 100 }, (_, i) => ({ name: `file-${i}`, size: 1, mode: 0o644, is_dir: false }));
    await page.route(/\/fs\/list\?/, (route) =>
        route.fulfill({ json: { entries, browse: true, snapshot: "s", total: 100, dir_total: 0, offset: 0, has_more: false, complete: true, paged: true } }),
    );
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/files`);
    await expect(page.getByText("file-99")).toBeAttached();
    await expectFlush(page);
});
