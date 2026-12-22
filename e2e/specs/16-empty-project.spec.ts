import { expect, test } from "../fixtures/test";

import { loginAsAdmin, shotPath } from "../fixtures/auth";

// Empty-state coverage: staging has no listener and no agent, so its
// Fleet table view renders the "No hosts yet" empty state. Default
// project is now populated thanks to the baseline agent in
// globalSetup.
test.describe("empty project", () => {
    test("staging fleet page shows the empty state CTA", async ({ page }) => {
        await loginAsAdmin(page);

        // Click the Staging tile directly from the landing grid.
        await page.getByRole("button", { name: /Staging created/i }).click();
        await expect(page).toHaveURL(/\/projects\/staging\/overview$/);

        await page.getByRole("link", { name: /Hosts$/ }).click();
        await expect(page).toHaveURL(/\/projects\/staging\/hosts(?:\?.*)?$/);

        await expect(
            page.getByTestId("hosts-table").getByText("No hosts yet"),
        ).toBeVisible();
        // The one button is in the empty state, not also in the heading.
        await expect(page.getByRole("link", { name: "Enroll agent" })).toHaveCount(1);

        await page.screenshot({
            path: shotPath("21-hosts-empty.png"),
            fullPage: false,
        });
    });
});
