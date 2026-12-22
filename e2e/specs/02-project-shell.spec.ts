import { expect, test } from "../fixtures/test";

import { loginAsAdmin, shotPath } from "../fixtures/auth";

test.describe("project shell", () => {
    test("the header has the brand, the switchers, seven tabs and the user menu", async ({ page }) => {
        await loginAsAdmin(page);
        // Click into the Default project tile (SPA nav, preserves in-memory
        // session) instead of page.goto which would full-reload and force
        // a session rehydrate. Card with interactive+onClick exposes
        // role=button (see components/Card.tsx).
        await page
            .getByRole("button", { name: /Default created/i })
            .click();
        await expect(page).toHaveURL(/\/projects\/default\/overview$/);

        // Server switcher lives in the top bar (the standalone server
        // rail column was retired in 2026-04 IA pass).
        await expect(page.getByTestId("server-switcher-trigger")).toBeVisible();
        await expect(page.getByRole("link", { name: "Platypus, all projects" })).toBeVisible();
        await expect(page.getByTestId("project-switcher-trigger")).toBeVisible();
        await expect(page.getByTestId("user-menu-trigger")).toBeVisible();
        await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link")).toHaveText([
            "Overview",
            "Hosts",
            "Alerts",
            "Activity",
            "Security",
            "Inventory",
            "Settings",
        ]);
        await page.screenshot({ path: shotPath("03-sidebar.png"), fullPage: false });
    });
});
