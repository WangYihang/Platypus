import type { Page } from "@playwright/test";

import { fakeAlerts } from "../fixtures/alerts";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// The timeline of a host (#468).
const HOST = "/projects/default/hosts/host-web";

const open = async (page: Page, query = "") => {
    await page.goto(`${HOST}/timeline${query}`);
    return page.getByTestId("host-view-body-timeline");
};

test("the timeline has every source by day, and folds what repeats", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const view = await open(page);
    await expect(view.getByRole("rowheader").or(view.locator("th[scope=rowgroup]")).first()).toContainText(/day, \d+ \w+ \d{4}/);
    for (const text of ["Login from 198.51.100.77", "chmod +x /tmp/x.sh", "Agent reconnected", "deploy logged in from", "file.write /etc/nginx/nginx.conf", "Removed: Container old-cache"]) {
        await expect(view.getByRole("cell", { name: text }), text).toBeVisible();
    }
    await expect(view.getByText("failed logins from")).toHaveCount(0);
    await expect(view).toContainText("Commands without a time");

    await view.getByRole("checkbox", { name: "Failed logins" }).click();
    await expect(page).toHaveURL(/failed=1/);
    await view.getByText("19 failed logins from 198.51.100.77").click();
    await expect(view.getByText("Failed login from 198.51.100.77")).toHaveCount(6);
    await expect(view.getByText("root and 2 more")).toBeVisible();
});

test("a row opens its details and leads to its page", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const view = await open(page, "?source=changes");
    await view.getByText("Changed: Cron job in /etc/cron.d/backup").click();
    await expect(view).toContainText("*/10 * * * *");
    await expect(view).toContainText("It happened after");
    await view.getByRole("link", { name: "Open Autostart" }).click();
    await expect(page).toHaveURL(/\/autostart\?q=/);
});

test("events dated in the future are counted, and shown when asked for", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const view = await open(page);
    await expect(view).toContainText("3 events are dated in the future");
    const later = page.waitForRequest((r) => /\/timeline\?.*until=253402300799/.test(r.url()));
    await view.getByRole("button", { name: "Show them" }).click();
    await later;
    await expect(view.getByText("dated in the future")).toHaveCount(0);
});

test("an alert leads to what happened around its time", async ({ page }) => {
    await fakeFleet(page);
    await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/alerts?kind=login_after_failures");
    await page.getByTestId("alerts-table").getByRole("button", { name: "Details" }).first().click();
    const asked = page.waitForRequest((r) => /\/hosts\/host-web\/timeline\?/.test(r.url()));
    await page.getByRole("link", { name: "What happened around this time" }).click();
    const params = new URL((await asked).url()).searchParams;
    expect(Number(params.get("until")) - Number(params.get("since"))).toBe(7201);
    expect(params.getAll("source")).toContain("failed_logins");
    const view = page.getByTestId("host-view-body-timeline");
    await expect(view).toContainText("One hour before to one hour after");
    await view.getByRole("button", { name: "Show all times" }).click();
    await expect(page).not.toHaveURL(/around=/);
});

test("a login leads to what happened around its time", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${HOST}/logins`);
    await page.getByTestId("login-timeline-table").getByRole("link", { name: "What happened around this time" }).first().click();
    await expect(page).toHaveURL(/\/timeline\?around=\d+$/);
});

test("a viewer is told what is not shown", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    const view = await open(page);
    await expect(view).toContainText("Logins, failed logins and commands are not shown: you need inventory:history.");
    await expect(view.getByRole("checkbox", { name: "Failed logins" })).toHaveCount(0);
    await expect(view.getByText("chmod")).toHaveCount(0);
    await expect(view.getByRole("cell", { name: "Agent reconnected" })).toBeVisible();
    await view.getByText("Changed: Cron job in").click();
    await expect(view).not.toContainText("correct-horse");
});

test("the timeline fits a phone, and says when there is nothing", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await fakeFleet(page);
    await loginAsAdmin(page);
    const view = await open(page);
    await expect(view.getByRole("listitem").filter({ hasText: "Agent reconnected" })).toBeVisible();
    await expect(view.locator("table")).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

    await fakeFleet(page, { empty: true });
    await page.reload();
    await expect(view).toContainText("Nothing happened yet");
});
