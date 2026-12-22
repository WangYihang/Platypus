import { expect, test } from "../fixtures/test";

import { loginAsAdmin, shotPath } from "../fixtures/auth";

test.describe("project overview dashboard", () => {
    test("attention, fleet and activity render", async ({ page }) => {
        await loginAsAdmin(page);
        await page.getByRole("button", { name: /Default created/i }).click();
        await expect(page).toHaveURL(/\/projects\/default\/overview$/);

        for (const name of ["Needs attention", "Fleet", "Top hosts", "Sessions, last 24 hours", "Recent activity"]) {
            await expect(page.getByRole("region", { name })).toBeVisible();
        }
        await expect(page.getByTestId("overview-skeleton")).toHaveCount(0);
        await expect(page.getByTestId("attention-checking")).toHaveCount(0);

        await page.screenshot({
            path: shotPath("04-project-overview.png"),
            fullPage: true,
        });
    });
});
