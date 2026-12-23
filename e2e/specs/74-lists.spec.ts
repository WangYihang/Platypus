import type { Page } from "@playwright/test";

import { loginAsAdmin, loginAsMember, openBaselineHost } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// The lists besides the hosts on the shared table (#530).

const P = "/projects/default";
const FINGERPRINT = "SHA256:8Qm3vXyT0dJ5kLr2wBz7NfAe9HsUcGp4iRo1tVqYxMk";
const rows = (page: Page, id: string) => page.getByTestId(`${id}-table`).locator("tbody > tr");

test("sessions, paged by the server: it searches, filters and sorts, and the URL keeps it", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/activity/sessions`);
    const list = rows(page, "sessions");
    await expect(list).toHaveCount(50);
    // Not the count of all: the rest is not loaded.
    await expect(page.getByText("50+ sessions")).toBeVisible();
    await expect(list.first()).toContainText("live");
    await page.getByTestId("load-more").click();
    await expect(list).toHaveCount(70);
    await expect(page.getByText("70 sessions")).toBeVisible();

    await page.getByRole("columnheader", { name: "Connected" }).getByRole("button").click();
    await expect(list.first()).toContainText("session-070");
    await expect(list).toHaveCount(50);

    // The host filter looks hosts up as one types.
    await page.getByRole("button", { name: "Host" }).first().click();
    await page.getByRole("textbox", { name: "Find host" }).fill("cache");
    await page.getByRole("checkbox", { name: "cache-fra-01" }).click();
    await page.keyboard.press("Escape");
    await expect(list).toHaveCount(10);
    await page.getByRole("searchbox").fill("deploy");
    await expect(list).toHaveCount(2);
    await expect(page).toHaveURL(`${P}/activity/sessions?sort=connected_at&host_id=host-cache&q=deploy`);
    await page.reload();
    await expect(list).toHaveCount(2);
    await expect(page.getByRole("list", { name: "Active filters" })).toContainText("cache-fra-01");
    await page.getByRole("searchbox").fill("nobody");
    await expect(page.getByText("No sessions match")).toBeVisible();
    await page.getByRole("button", { name: "Clear filters" }).click();
    await expect(list).toHaveCount(50);
});

test("permissions, a complete list: the browser searches, filters and sorts", async ({ page }) => {
    await loginAsAdmin(page);
    const asked: string[] = [];
    page.on("request", (r) => /\/admin\/permissions/.test(r.url()) && asked.push(r.url()));
    await page.goto("/admin/access-control");
    await page.getByRole("tab", { name: "Permissions" }).click();
    const list = rows(page, "permissions");
    await expect(list.filter({ hasText: "hosts:read" })).toHaveCount(1);
    const all = await list.count();
    await expect(page.getByText(`${all} permissions`)).toBeVisible();
    const slugs = () => list.locator("td:first-child").allTextContents();
    expect(await slugs()).toEqual([...(await slugs())].sort());

    await page.getByRole("button", { name: "Resource" }).first().click();
    await page.getByRole("menuitemcheckbox", { name: /^hosts/ }).click();
    await page.keyboard.press("Escape");
    await expect(list.filter({ hasNotText: /^hosts:/ })).toHaveCount(0);
    expect(await list.count()).toBeGreaterThan(1);
    await page.getByRole("searchbox", { name: "Search permissions" }).fill("hosts:read");
    await expect(list).toHaveCount(1);
    await expect(page.getByText(`1 of ${all} permissions`)).toBeVisible();
    expect(asked).toHaveLength(1);
});

test("an SSH key is searched for on every host", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/inventory`);
    await page.getByRole("tab", { name: "SSH keys" }).click();
    const search = page.getByRole("search");
    // It opens on every key.
    const list = rows(page, "ssh-key-matches");
    await expect(list.filter({ hasText: "ed25519" }).first()).toBeVisible();
    expect(await list.count()).toBeGreaterThan(1);
    const box = search.getByLabel("Fingerprint, or part of the comment");
    const asked = page.waitForRequest((r) => r.url().includes("/ssh-keys/search?fingerprint=SHA256"));
    await box.fill(FINGERPRINT);
    await box.press("Enter");
    await asked;
    await expect(list).toHaveCount(1);
    await expect(list).toContainText("ada@laptop");
    // What was searched for is not left in the address bar.
    await expect(page).toHaveURL(`${P}/inventory?kind=ssh-keys`);

    await box.fill("ci");
    await box.press("Enter");
    await expect(list).toContainText("from=198.51.100.0/24");
    await list.getByRole("link", { name: "web-fra-01" }).click();
    await expect(page).toHaveURL(`${P}/hosts/host-web/ssh`);
});

test("logins are searched on every host", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const asked: string[] = [];
    page.on("request", (r) => /auth-events\/search/.test(r.url()) && asked.push(new URL(r.url()).search));
    await page.goto(`${P}/inventory?kind=logins`);
    const search = page.getByRole("search");
    const list = rows(page, "login-matches");
    await expect(list.nth(1)).toBeVisible();
    // Opening it is one search, as each is recorded.
    expect(asked).toEqual([""]);
    // What is chosen applies at once, what is typed when it is submitted.
    await search.getByLabel("User", { exact: true }).fill("root");
    await search.getByRole("combobox", { name: "Result" }).click();
    await page.getByRole("option", { name: "Failure" }).click();
    await expect.poll(() => asked).toEqual(["", "?result=failure"]);
    await search.getByRole("button", { name: "Search" }).click();
    await expect.poll(() => asked).toEqual(["", "?result=failure", "?result=failure&user=root"]);
    await expect(list).toHaveCount(1);
    await expect(list).toContainText("203.0.113.200");
    await expect(list).toContainText("5 times");
    await expect(page.getByRole("button", { name: "Export CSV" })).toBeEnabled();
});

test("a viewer finds keys without what is hidden, and no logins", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(`${P}/inventory?kind=ssh-keys`);
    const box = page.getByLabel("Fingerprint, or part of the comment");
    await box.fill("ci");
    await box.press("Enter");
    await expect(rows(page, "ssh-key-matches").filter({ hasText: "from=Hidden" })).toHaveCount(1);
    await expect(page.getByText("[redacted]")).toHaveCount(0);
    await page.getByRole("tab", { name: "Logins" }).click();
    await expect(page.getByText(/inventory:history/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Export CSV" })).toHaveCount(0);
});

test("lists stack their rows on a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await fakeFleet(page);
    await loginAsAdmin(page);
    for (const [url, id, text] of [
        [`${P}/activity/sessions`, "sessions", "web-fra-01"],
        [`${P}/hosts/host-web/timeline?source=connections`, "host-timeline", "Agent connected"],
        ["/admin/users", "users", "Reset password"],
    ]) {
        await page.goto(url);
        const table = page.getByTestId(`${id}-table`);
        await expect(table.getByRole("listitem").filter({ hasText: text }).first()).toBeVisible();
        await expect(table.locator("table")).toHaveCount(0);
        expect(await page.evaluate(() => document.documentElement.scrollWidth), url).toBeLessThanOrEqual(390);
    }
});

test("a host's processes sort in the browser", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByTestId("host-view-processes").click();
    const list = rows(page, "processes");
    await expect(list.first()).toBeVisible();
    await page.getByRole("columnheader", { name: "PID" }).getByRole("button").click();
    await expect(list.first().locator("td").first()).toHaveText("1");
});
