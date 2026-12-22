import { expect, test } from "../fixtures/test";
import { loginAsAdmin, shotPath } from "../fixtures/auth";

test.describe("host view", () => {
    test("click row lands on Info tab with header and the sidebar", async ({
        page,
    }) => {
        await loginAsAdmin(page);
        await page.getByRole("button", { name: /Default created/i }).click();
        await page.getByRole("link", { name: /Hosts$/ }).click();
        await expect(page).toHaveURL(/\/projects\/default\/hosts(?:\?.*)?$/);

        // A click anywhere on the row opens the host.
        const row = page
            .getByTestId("hosts-table")
            .locator("table tbody tr")
            .first();
        await expect(row).toBeVisible({ timeout: 10_000 });
        await row.click();
        await expect(page).toHaveURL(/\/projects\/default\/hosts\/[^/]+\/info$/);
        for (const key of ["info", "files", "processes", "sessions"]) {
            await expect(page.getByTestId(`host-view-${key}`)).toBeVisible();
        }
        // "Open terminal" button lives in the page header actions
        // row. Match the exact name: role names match by substring
        // unless `exact` is set, so without it the shell-picker
        // chevron joined to it ("Open terminal with a shell", #500)
        // resolves too.
        await expect(
            page
                .getByTestId("shell-content-frame")
                .getByRole("button", { name: "Open terminal", exact: true }),
        ).toBeVisible();

        await page.screenshot({
            path: shotPath("15-host-info.png"),
            fullPage: false,
        });
    });
});
