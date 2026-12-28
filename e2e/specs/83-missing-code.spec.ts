// Not the console watcher: the browser logs the missing file.
import { type Page, expect, test } from "@playwright/test";

import { fillLogin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";

// After an update of the server an open page asks for code that is gone.
test.use({ baseURL: backendURL });

const CODE = /\/assets\/AlertsShell-|\/assets\/AlertsPage-/;

async function login(page: Page) {
    await page.goto("/login");
    await fillLogin(page, undefined, undefined, backendURL);
    await expect(page).toHaveURL(/\/projects/);
}

test("a page whose code is gone loads again and says why", async ({ page }) => {
    await login(page);
    await page.goto("/projects/default");
    // A new page asks for the new files.
    page.once("load", () => void page.unroute(CODE));
    await page.route(CODE, (route) => route.fulfill({ status: 404 }));
    await page.getByRole("link", { name: /^Alerts/ }).first().click();
    await expect(page.getByText(/The page was loaded again/)).toBeVisible({ timeout: 15_000 });
    await expect(page).toHaveURL(/\/projects\/default\/alerts/);
    await expect(page.getByTestId("alerts-table")).toBeVisible();
});

test("a terminal stays open when a page's code is gone", async ({ page }) => {
    await login(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/info`);
    const open = page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true });
    await expect(open).toBeEnabled({ timeout: 15_000 });
    await open.click();
    const shell = page.locator(".xterm-rows").first();
    await expect(shell).toContainText(/[$#%>]/, { timeout: 15_000 });
    await page.route(CODE, (route) => route.fulfill({ status: 404 }));
    await page.getByRole("link", { name: /^Alerts/ }).first().click();
    const missing = page.getByRole("alert").filter({ hasText: "Part of the page could not be loaded" });
    // The terminal is there again after a reload, so nothing warns of it.
    await expect(missing).toBeVisible({ timeout: 15_000 });
    await expect(missing).not.toContainText("terminal");
    await expect(missing.getByRole("button", { name: "Reload page" })).toBeVisible();

    await page.locator(".xterm-helper-textarea").first().focus();
    await page.keyboard.type("echo $((40+2))x\n");
    await expect(shell).toContainText("42x");

    await page.unroute(CODE);
    await missing.getByRole("button", { name: "Try again" }).click();
    await expect(page.getByTestId("alerts-table")).toBeVisible();
    await expect(shell).toContainText("42x");
});
