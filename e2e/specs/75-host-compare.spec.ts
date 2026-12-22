import type { Page } from "@playwright/test";

import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Hosts side by side (#473). The answers are made up in the browser; what
// counts as different is tested in Go.

const P = "/projects/default";
const COMPARE = `${P}/inventory/compare`;
const THREE = "host=host-web&host=host-cache&host=host-ad";
const rows = (page: Page) => page.getByTestId("comparison-table").locator("tbody > tr");
const row = (page: Page, name: string) => rows(page).filter({ has: page.getByText(name, { exact: true }) });

test("hosts ticked in the list are compared, differences first, and the link keeps the filters", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts`);
    await page.getByRole("checkbox", { name: "Select web-fra-01" }).click();
    const button = page.getByTestId("selection-bar").getByRole("button", { name: "Compare" });
    await expect(button).toBeDisabled();
    await page.getByRole("checkbox", { name: "Select cache-fra-01" }).click();
    await button.click();
    await expect(page).toHaveURL(`${COMPARE}?host=host-cache&host=host-web`);
    await expect(rows(page)).toHaveCount(6);
    await expect(rows(page).nth(2)).toContainText("Different");
    await expect(rows(page).nth(3)).toContainText("Unknown");
    await page.getByRole("button", { name: "Status" }).first().click();
    await page.getByRole("menuitemcheckbox", { name: /Different/ }).click();
    await page.keyboard.press("Escape");
    await expect(rows(page)).toHaveCount(3);
    await expect(row(page, "Kernel")).toContainText("6.12.13-0-virt");
    await expect(page.getByRole("note").filter({ hasText: "Not compared and not in this list: 1 without enough data." })).toBeVisible();
    await expect(page.getByRole("note").filter({ hasText: /data is up to 4d .* apart/ })).toBeVisible();

    await page.reload();
    await expect(rows(page)).toHaveCount(3);
    await page.getByRole("button", { name: "Clear all" }).click();
    await expect(rows(page)).toHaveCount(6);

    // Another host, found as one types.
    await page.getByRole("button", { name: "Hosts (2)" }).click();
    await page.getByRole("textbox", { name: "Find a host" }).fill("ad-");
    await page.getByRole("checkbox", { name: "ad-ams-01" }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("columnheader", { name: "ad-ams-01" })).toBeVisible();
    await expect(page).toHaveURL(`${COMPARE}?host=host-cache&host=host-web&host=host-ad`);
});

test("hidden and unknown values are not shown as differences", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${COMPARE}?section=environment&${THREE}`);
    const hidden = row(page, "REDIS_PASSWORD");
    await expect(hidden).toContainText("Not compared");
    await expect(hidden.getByText("Hidden", { exact: true })).toHaveCount(2);
    await expect(hidden).toContainText("No data");
    await expect(row(page, "HTTP_PROXY")).toContainText("Missing");

    const hosts = page.getByRole("list", { name: "Compared hosts" });
    await expect(hosts.getByRole("listitem").nth(1)).toContainText("Incomplete");
    await expect(hosts.getByRole("listitem").nth(1)).toContainText("process 2087: permission denied");
    await expect(hosts.getByRole("listitem").nth(2)).toContainText("No data, not compared");

    await expect(row(page, "LANG")).toContainText("5 processes");
    await row(page, "LANG").getByRole("button", { name: "Details" }).click();
    await expect(page.getByText("en_US.UTF-8")).toBeVisible();
    await expect(page.getByText("from 5 processes of this name; 2 more values")).toBeVisible();
    await page.getByRole("button", { name: "Show whole values" }).click();
    await expect(page.getByText("ja_JP.UTF-8")).toBeVisible();
});

test("packages are read on request, then paged, searched and exported", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${COMPARE}?${THREE}`);
    await page.getByRole("tab", { name: "Packages" }).click();
    await expect(page.getByText("Nothing to compare yet")).toBeVisible();
    await page.getByRole("button", { name: "Read now" }).click();
    await expect(rows(page)).toHaveCount(50);
    await expect(page.getByText("Could not be read now: agent is offline")).toBeVisible();
    await page.getByTestId("load-more").click();
    await expect(rows(page)).toHaveCount(64);
    await page.getByRole("searchbox", { name: "Search packages" }).fill("nginx");
    await expect(rows(page)).toHaveCount(1);
    await expect(page.getByText("1 package", { exact: true })).toBeVisible();
    const file = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export CSV" }).click();
    expect((await file).suggestedFilename()).toBe("inventory-compare-default.csv");
    await page.getByRole("searchbox").fill("nothing-like-it");
    await expect(page.getByText("No packages match")).toBeVisible();
});

test("a viewer compares what a viewer may read", async ({ page }) => {
    const asked: string[] = [];
    page.on("request", (r) => r.url().includes("section=packages") && asked.push(r.url()));
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(`${COMPARE}?${THREE}`);
    await expect(row(page, "Platform")).toContainText("Different");
    await page.getByRole("tab", { name: "Packages" }).click();
    await expect(page.getByText("You need permission to invoke arbitrary agent RPCs (programmatic interface)")).toBeVisible();
    expect(asked).toEqual([]);
});

test("a comparison stacks on a phone, and says what to do without hosts", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(COMPARE);
    await expect(page.getByText("Choose hosts to compare")).toBeVisible();
    await page.goto(`${COMPARE}?section=environment&${THREE}`);
    const first = page.getByTestId("comparison-table").getByRole("listitem").first();
    await expect(first).toContainText("LANG");
    await expect(first).toContainText("web-fra-01");
    await expect(page.locator("table")).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    // The row of sections is wider than the phone: the chosen one shows, but
    // for a fraction of a pixel.
    await page.goto(`${COMPARE}?section=listeners&${THREE}`);
    await expect(page.getByRole("tab", { name: "Listening ports" })).toBeInViewport({ ratio: 0.99 });
    await page.goto(`${COMPARE}?section=packages&${THREE}`);
    await expect(page.getByRole("tab", { name: "Packages" })).toBeInViewport({ ratio: 0.99 });
});
