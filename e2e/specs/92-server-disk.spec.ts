import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";

// The server's own checks, with a disk that gets full: a notice on every page, the row that says what to do, and once
// nothing can be saved the notice about that.
test("an administrator sees that the server has a problem, and is told when its disk is full", async ({ page }) => {
    const GiB = 2 ** 30;
    await page.route("**/api/v1/admin/checks", async (route) => {
        const response = await route.fetch();
        const { checks } = await response.json();
        const disk = {
            name: "disk", about: "/data", state: "warning", as_of: new Date().toISOString(), link: "/admin/settings", fix: { code: "disk_recordings" },
            reason: { code: "disk_low_part", values: { free_bytes: 3 * GiB, total_bytes: 40 * GiB, largest_part: "recordings", largest_bytes: 12 * GiB } },
        };
        const others = checks.filter((c: { name: string; state: string }) => c.name !== "disk" && c.state === "ok");
        await route.fulfill({ response, json: { checks: [disk, ...others], problems: 1, unknown: 0 } });
    });
    let full = false;
    await page.route("**/api/v1/info", async (route) => {
        const response = await route.fetch();
        const info = await response.json();
        await route.fulfill({ response, json: full ? { ...info, cannot_save: { problem: "disk_full", since: "2026-12-25T00:00:00Z", free_bytes: 0, total_bytes: 40 * GiB } } : info });
    });
    await loginAsAdmin(page);
    await page.getByRole("link", { name: "1 server problem" }).click();
    const checks = page.getByTestId("server-checks");
    await expect(checks.getByRole("heading", { name: "1 problem needs attention" })).toBeVisible();
    await expect(checks.getByRole("listitem").first()).toContainText("3.0 GiB free of 40.0 GiB. Most of it is taken by: Recordings, 12.0 GiB.");
    // These are what the server says of itself.
    await expect(checks.getByRole("listitem").filter({ hasText: "Database" })).toContainText("can be read and written");
    await expect(checks.getByRole("listitem").filter({ hasText: "File storage" })).toContainText("can be written");
    const notice = page.getByRole("alert").filter({ hasText: "The server's disk is full" });
    await expect(notice).toHaveCount(0);
    full = true;
    await expect(notice).toBeVisible({ timeout: 15_000 });
    await checks.getByRole("link", { name: "how long they are kept" }).click();
    await expect(page).toHaveURL(/\/admin\/settings/);
});
