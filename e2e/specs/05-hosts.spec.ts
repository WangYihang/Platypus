import { expect, test } from "../fixtures/test";
import { loginAsAdmin, shotPath } from "../fixtures/auth";

// Hosts is the project's host inventory.
test.describe("hosts", () => {
    test("populated list shows the baseline agent's host", async ({ page }) => {
        await loginAsAdmin(page);
        await page.getByRole("button", { name: /Default created/i }).click();
        await page.getByRole("link", { name: /Hosts$/ }).click();
        await expect(page).toHaveURL(/\/projects\/default\/hosts(?:\?.*)?$/);

        // baseline agent registered in globalSetup → exactly 1 host row.
        const table = page.getByTestId("hosts-table");
        const rows = table.locator("table tbody tr");
        await expect(rows).toHaveCount(1, { timeout: 10_000 });

        await expect(table.getByText("1 host", { exact: true })).toBeVisible();

        await page.screenshot({
            path: shotPath("08-hosts-list.png"),
            fullPage: false,
        });
    });
});
