import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// Which services failed or keep restarting (#583).
const URL = "/projects/default/hosts/host-web/services";

test("Services says first what failed, why, and its last log lines", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(URL);
    const view = page.getByTestId("host-view-body-services");
    const failed = view.getByTestId("failed-services");
    const rows = failed.getByRole("button", { expanded: false });
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toContainText(/Failed.*backup-db\.service.*Exit code 1.*3h/);
    await expect(rows.last()).toContainText(/Keeps restarting.*api-worker\.service.*Out of memory/);
    await expect(view).toContainText("ran again between two collections is not seen");

    await rows.first().click();
    await expect(failed).toContainText("journalctl -u backup-db.service");
    await expect(failed).toContainText("Last good run");
    await expect(failed.getByRole("listitem")).toHaveCount(2);
    await expect(failed.getByRole("listitem").first()).toContainText("pg_dump: error");
    await expect(failed.getByRole("link", { name: "Open Logs" })).toHaveAttribute("href", /\/host-web\/logs\?unit=backup-db\.service$/);

    await expect(view.getByRole("region", { name: "All services" })).toBeVisible();
    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 87 services and timers")).toBeVisible();
    expect(fleet.calls).toContain("POST /hosts/host-web/services/refresh");
});

test("the list of problems leads to the services of the host", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/inventory/problems");
    const row = page.getByTestId("problems-table").locator("tbody tr").filter({ hasText: "Service failed" });
    await expect(row).toContainText("backup-db.service: exit code 1");
    await row.getByRole("link", { name: "web-fra-01" }).click();
    await expect(page).toHaveURL(/hosts\/host-web\/services/);
});
