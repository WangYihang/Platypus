import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";

// The server's own disk: a warning before it is full, and a notice on every page once nothing can be saved.
test("an administrator is warned of the disk of the server, and told when it is full", async ({ page }) => {
    await page.route("**/api/v1/admin/storage", (route) => route.fulfill({ json: {
        disks: [{ path: "/data", holds: ["data"], free_bytes: 3 * 2 ** 30, total_bytes: 40 * 2 ** 30, warn_below_bytes: 4 * 2 ** 30, level: "low" }],
        parts: [{ name: "recordings", bytes: 12 * 2 ** 30 }],
    } }));
    let full = false;
    await page.route("**/api/v1/info", async (route) => {
        const response = await route.fetch();
        const info = await response.json();
        await route.fulfill({ response, json: full ? { ...info, cannot_save: { problem: "disk_full", since: "2026-12-25T00:00:00Z", free_bytes: 0, total_bytes: 40 * 2 ** 30 } } : info });
    });
    await loginAsAdmin(page);
    await page.getByRole("link", { name: "Disk of the server: 3.0 GiB free" }).click();
    await expect(page.getByText("12.0 GiB")).toBeVisible();
    const notice = page.getByRole("alert").filter({ hasText: "The server's disk is full" });
    await expect(notice).toHaveCount(0);
    full = true;
    await expect(notice).toBeVisible({ timeout: 15_000 });
});
