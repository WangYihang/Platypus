import { expect, test } from "../fixtures/test";

import { loginAsAdmin } from "../fixtures/auth";

// While the hosts load, placeholder rows stand under the real header, so
// the data only replaces them.
test.describe("hosts skeleton while loading", () => {
    test("shows N skeleton rows during the hosts fetch, then real data", async ({
        page,
    }) => {
        await loginAsAdmin(page);

        // Slow the hosts API so we can observe the skeleton.
        await page.route(/\/api\/v1\/projects\/[^/]+\/hosts(?:\?|$)/, async (route) => {
            await new Promise((r) => setTimeout(r, 1500));
            return route.continue();
        });

        await page.goto("/projects/default/hosts");

        const skeletons = page.locator('[data-testid="hosts-row-skeleton"]');
        await expect(
            skeletons.first(),
            "hosts skeleton placeholder didn't render during fetch",
        ).toBeVisible({ timeout: 5_000 });
        const count = await skeletons.count();
        expect(count, `expected ≥4 skeleton rows; got ${count}`).toBeGreaterThanOrEqual(4);

        // Once the response lands, the skeletons must go away — no
        // permanent layout-shifting double render.
        await expect(skeletons.first()).toBeHidden({ timeout: 10_000 });
    });
});
