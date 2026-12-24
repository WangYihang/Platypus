import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";

// Admin > Settings used to squash its cards to fit the window and clip
// their fields, with nothing to scroll (#525).
for (const [width, height] of [[1440, 900], [1280, 720], [390, 844]]) {
    test(`every setting is reachable at ${width}x${height}`, async ({ page }) => {
        await loginAsAdmin(page);
        await page.setViewportSize({ width, height });
        await page.goto("/admin/settings");
        const r = await fetch(`${backendURL}/api/v1/admin/settings`, {
            headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        });
        const { settings } = (await r.json()) as { settings: { key: string }[] };
        expect(settings.length).toBeGreaterThan(0);
        const rows = page.locator('[data-testid^="setting-"]');
        await expect(rows).toHaveCount(settings.length);
        for (const { key } of settings) {
            const row = page.getByTestId(`setting-${key}`);
            await row.scrollIntoViewIfNeeded();
            // toBeInViewport takes clipping ancestors into account.
            await expect(row.locator("input, textarea, [role=switch], [role=combobox]").first()).toBeInViewport({ ratio: 1 });
            await expect(row.getByText(key, { exact: false }).last()).toBeInViewport({ ratio: 1 });
        }
        const clipped = await page
            .locator("[data-slot=card]")
            .evaluateAll((cards) => cards.filter((c) => c.scrollHeight > c.clientHeight + 1 || c.scrollWidth > c.clientWidth + 1).length);
        expect(clipped).toBe(0);
    });
}
