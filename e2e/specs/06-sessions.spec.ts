import { expect, test } from "../fixtures/test";

import { loginAsAdmin, shotPath } from "../fixtures/auth";

// Sessions used to be the Fleet's Timeline view; the Fleet → Hosts IA
// move promoted the project-wide rollups (Sessions / Events /
// Recordings / Transfers) into their own /activity/<sub-tab>
// surface. Live or closed is the Status filter of the table.
test.describe("activity · sessions", () => {
    test("Sessions tab lists sessions and filters the live ones", async ({ page }) => {
        await loginAsAdmin(page);
        await page.goto("/projects/default/activity/sessions");
        await expect(page).toHaveURL(/\/projects\/default\/activity\/sessions$/);

        const rows = page.getByTestId("sessions-table").locator("tbody tr").filter({ has: page.getByRole("link") });
        await expect(rows.first()).toBeVisible();
        const live = page.waitForRequest((r) => /\/sessions\?.*live=true/.test(r.url()));
        await page.getByRole("button", { name: "Status" }).click();
        await page.getByRole("menuitemcheckbox", { name: "Live" }).click();
        await live;
        await page.keyboard.press("Escape");
        await expect(page).toHaveURL(/\?state=live$/);
        await expect(rows.first()).toContainText("live");
        await expect(rows.filter({ hasText: "closed" })).toHaveCount(0);

        await page.screenshot({
            path: shotPath("09-sessions-list.png"),
            fullPage: false,
        });
    });
});
