// Not the console watcher: the browser logs the missing file.
import { expect, test } from "@playwright/test";

import { fillLogin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";

// After an update of the server an open page asks for code that is gone.
test.use({ baseURL: backendURL });

const CODE = /\/assets\/AlertsShell-|\/assets\/AlertsPage-/;

test("a page whose code is gone loads again and says why", async ({ page }) => {
    await page.goto("/login");
    await fillLogin(page, undefined, undefined, backendURL);
    await expect(page).toHaveURL(/\/projects/);
    await page.goto("/projects/default");
    let missing = 0;
    await page.route(CODE, (route) => (missing++ < 2 ? route.fulfill({ status: 404 }) : route.fallback()));
    await page.getByRole("link", { name: /^Alerts/ }).first().click();
    await expect(page.getByText(/The page was loaded again/)).toBeVisible({ timeout: 15_000 });
    await expect(page).toHaveURL(/\/projects\/default\/alerts/);
    await expect(page.getByTestId("alerts-table")).toBeVisible();
});
