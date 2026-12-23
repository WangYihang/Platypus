import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// What the installed packages have that is known to be vulnerable (#603).
const PAGE = "/projects/default/inventory/vulnerabilities";

test("the worst that an update repairs comes first, and leads to its hosts", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/inventory/problems");
    await page.getByRole("link", { name: "Vulnerabilities", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${PAGE}$`));
    const table = page.getByTestId("vulnerabilities-table");
    const rows = table.locator("tbody tr");
    await expect(rows).toHaveCount(4);
    await expect(rows.first()).toContainText(/Critical.*CVE-2026-31789.*openssl.*3\.0\.18-1~deb12u2/);
    await expect(page.getByTestId("vulnerabilities-coverage")).toContainText("On 1 host the packages plugin is too old");
    await expect(page.getByTestId("vulnerabilities-sources")).toContainText("Debian, read 5 hours ago");
    await page.getByRole("checkbox", { name: "Also without a repair" }).click();
    await expect(rows.filter({ hasText: "CVE-2025-6020" })).toContainText("No repair yet");
    await page.getByRole("checkbox", { name: "Also the Linux kernel" }).click();
    await expect(rows).toHaveCount(6);

    await rows.first().getByText("CVE-2026-31789").click();
    const hosts = table.getByRole("region", { name: "Hosts" });
    await hosts.getByRole("listitem").filter({ hasText: "cache-fra-01" }).getByRole("button", { name: "Mark as expected" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Why").fill("Replaced next week");
    await dialog.getByRole("button", { name: "Mark as expected" }).click();
    await expect(hosts).toContainText("Replaced next week");
    await expect(rows.first()).toContainText("Expected on 1 host");
    expect(fleet.calls).toEqual(["PUT /problems/expected"]);

    await hosts.getByRole("link", { name: "web-fra-01" }).click();
    await expect(page).toHaveURL(/hosts\/host-web\/vulnerabilities/);
    const view = page.getByTestId("host-view-body-vulnerabilities");
    await expect(view.getByTestId("vulnerabilities-check")).toContainText("7 of 412 packages are not from the distribution");
    await expect(view.getByTestId("vulnerabilities-table").locator("tbody tr")).toHaveCount(4);
    await view.getByRole("button", { name: "Read packages now" }).click();
    await expect(page.getByText("The server compares them within a minute.")).toBeVisible();
});

test("it is off until an administrator turns it on", async ({ page }) => {
    await fakeFleet(page, { vulnerabilitiesOff: true });
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await expect(page.getByText("Known vulnerabilities are turned off")).toBeVisible();
    await page.getByRole("link", { name: "Open server settings" }).click();
    await expect(page.getByRole("switch", { name: "Known vulnerabilities" })).not.toBeChecked();
});

test("a viewer sees the list and may not mark", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(PAGE);
    await expect(page.getByTestId("vulnerabilities-table").locator("tbody tr")).toHaveCount(4);
    await expect(page.getByRole("button", { name: "Mark as expected" })).toHaveCount(0);
});
