import { expect, test } from "../fixtures/test";

import { loginWithForm } from "../fixtures/auth";
import { baseURL } from "../fixtures/env";

test.describe("auth", () => {
    test("login screen renders", async ({ page }) => {
        await page.goto(`${baseURL}/login`);
        await expect(
            page.getByRole("heading", { name: "Platypus" }),
        ).toBeVisible();
        await expect(page.getByText("Log in", { exact: true }).first()).toBeVisible();
        await expect(page.getByText("Bootstrap admin")).toBeVisible();
    });

    test("login lands on /projects", async ({ page }) => {
        await loginWithForm(page);
        await expect(page).toHaveURL(/\/projects$/);
        // Sidebar brand visible.
        await expect(page.getByText("Platypus", { exact: true }).first()).toBeVisible();
    });
});
