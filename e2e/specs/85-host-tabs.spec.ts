import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { barriers, expectAccessible } from "../fixtures/axe";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Work on several hosts at once (#681): a tab for each, and two side by side.
const HOSTS = "/projects/default/hosts";
const strip = (page: Page) => page.getByRole("navigation", { name: "Open hosts" });
const tabs = (page: Page) => strip(page).getByRole("link");
const tab = (page: Page, host: string) => strip(page).getByRole("link", { name: host });
const shown = (page: Page) => page.getByTestId("host-page").filter({ visible: true });
const view = (page: Page, name: string) => page.getByRole("complementary").getByRole("link", { name, exact: true });

test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page, { project: true });
    await loginAsAdmin(page);
});

async function openTwo(page: Page) {
    await page.goto(HOSTS);
    for (const name of ["web-fra-01", "web-fra-02"]) {
        await page.getByRole("row", { name: new RegExp(name) }).getByRole("checkbox").click();
    }
    await page.getByRole("button", { name: "Open", exact: true }).click();
    await expect(page).toHaveURL(`${HOSTS}/host-web/info`);
    await expect(tabs(page)).toHaveCount(2);
}

test("each host keeps its page in a tab, and is not asked for behind another", async ({ page }) => {
    // Who opens one host after the other sees no tabs.
    await page.goto(`${HOSTS}/host-web/info`);
    await expect(shown(page)).toHaveCount(1);
    await expect(strip(page)).toHaveCount(0);

    await page.clock.install();
    await openTwo(page);
    await view(page, "Usage").click();
    const week = shown(page).getByRole("tab", { name: "7 days" });
    await week.click();
    const memory = shown(page).getByRole("figure", { name: /^Memory/ });
    await memory.evaluate((e) => e.scrollIntoView());
    const at = (await memory.boundingBox())!.y;
    await tab(page, "web-fra-02").click();
    await expect(page).toHaveURL(`${HOSTS}/host-web-fra-02/info`);
    await expect(shown(page).getByRole("heading", { name: "web-fra-02" })).toBeVisible();

    const asked = new Set<string>();
    page.on("request", (r) => asked.add(/\/hosts\/(host-[\w-]+)/.exec(new URL(r.url()).pathname)?.[1] ?? ""));
    await page.clock.runFor(120_000);
    expect(asked).toContain("host-web-fra-02");
    expect(asked).not.toContain("host-web");

    // A host opened by its address gets a tab too, with a sign that it is offline.
    await page.getByRole("link", { name: /^Hosts/ }).first().click();
    await page.getByRole("link", { name: "cache-fra-01" }).click();
    await expect(tab(page, "cache-fra-01").getByRole("img", { name: "Offline" })).toBeVisible();

    await tab(page, "web-fra-01").click();
    await expect(week).toHaveAttribute("aria-selected", "true");
    expect((await memory.boundingBox())!.y).toBe(at);
    await page.reload();
    await expect(tabs(page)).toHaveCount(3);
    await expect(tab(page, "web-fra-01")).toHaveAttribute("aria-current", "page");
    await expect(page).toHaveURL(`${HOSTS}/host-web/usage`);

    await page.keyboard.press("Alt+PageDown");
    await expect(page).toHaveURL(/host-web-fra-02/);
    await page.keyboard.press("Alt+w");
    await expect(page).toHaveURL(/host-cache/);
    await tab(page, "cache-fra-01").click({ button: "right" });
    await page.getByRole("menuitem", { name: "Reopen web-fra-02" }).click();
    await expect(page).toHaveURL(/host-web-fra-02/);
    await expect(tabs(page)).toHaveCount(3);
    await expect(shown(page).getByRole("heading", { name: "web-fra-02" })).toBeVisible(); // a page that was closed is read again
    await expectAccessible(page);
});

test("two hosts side by side show the same page", async ({ page }) => {
    await openTwo(page);
    await page.getByRole("button", { name: "Show side by side" }).click();
    await page.getByRole("menuitem", { name: "web-fra-02" }).click();
    await expect(shown(page)).toHaveCount(2);
    await view(page, "Usage").click();
    const [left, right] = [shown(page).nth(0), shown(page).nth(1)];
    await expect(left.getByRole("heading", { name: "CPU" })).toBeVisible();
    await expect(right.getByRole("heading", { name: "CPU" })).toBeVisible();
    await expect(page).toHaveURL(`${HOSTS}/host-web/usage`);

    // The time is that of both, and the address goes with the one in use.
    const week = (side: typeof left) => side.getByRole("tab", { name: "7 days" });
    await week(right).click();
    await expect(page).toHaveURL(`${HOSTS}/host-web-fra-02/usage`);
    await expect(week(left)).toHaveAttribute("aria-selected", "true");

    // The pointer marks the same moment on the other side.
    await left.getByRole("figure", { name: /^CPU/ }).locator("svg").first().hover();
    for (const side of [left, right]) await expect(side.getByText(/, at most/).filter({ visible: true })).toHaveCount(1);
    const width = async () => (await right.boundingBox())!.width;
    const before = await width();
    await page.getByRole("separator", { name: "Widths of the two hosts" }).press("ArrowLeft");
    expect(await width()).toBeGreaterThan(before);
    // Both have the same parts, each within a region with the name of its host.
    await expect(page.getByRole("region", { name: "web-fra-02", exact: true })).toBeVisible();
    expect((await barriers(page)).filter((b) => !b.startsWith("landmark-unique"))).toEqual([]);

    await page.setViewportSize({ width: 1200, height: 900 });
    await expect(shown(page)).toHaveCount(1);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.getByRole("button", { name: "Show one host only" }).click();
    await expect(shown(page)).toHaveCount(1);
});
