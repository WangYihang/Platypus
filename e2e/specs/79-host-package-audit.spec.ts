import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Updates & trust view (#451).
const VIEW = "/projects/default/hosts/host-web/package-audit";

// A collection that could not find out which updates are missing.
const noAudit = {
    host_id: "host-ad", collected: true, collected_at_unix: Math.floor(Date.now() / 1000) - 60, incomplete: true, items_total: 1,
    types: { updates: 1 }, users: [], counts: {}, warnings: [], policy_mode: "full", findings: [],
};

test("Updates & trust shows what is missing, how old that is, and who is trusted", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(VIEW);
    const view = page.getByTestId("host-view-body-package-audit");
    const updates = view.getByTestId("updates-table").locator("tbody tr");
    const repositories = view.getByTestId("repositories-table").locator("tbody tr");

    const summary = view.getByRole("region", { name: "Updates", exact: true });
    await expect(summary).toContainText("2 pending");
    await expect(summary).toContainText("Not known for 1 more");
    await expect(summary).toContainText("9 days ago");
    await expect(summary).toContainText("Only looks for them");
    await expect(summary).toContainText("A newer kernel is installed");
    await expect(updates).toHaveCount(5);
    await expect(updates.nth(3)).toContainText("Not known");
    await expect(view.getByTestId("keys-table").locator("tbody tr")).toHaveCount(3);
    await expect(view.getByRole("region", { name: "Coverage" })).toContainText("were not refreshed");

    // From a finding to its rows; each table has filters of its own.
    await view.getByRole("button", { name: /Security updates are not installed/ }).click();
    await view.getByRole("button", { name: "Show the updates" }).click();
    await expect(updates).toHaveCount(2);
    await view.getByRole("button", { name: /without a check of who made them/ }).click();
    await view.getByRole("button", { name: "Show the repositories" }).click();
    await expect(repositories).toHaveCount(1);
    await expect(updates).toHaveCount(2);
    await repositories.first().click();
    await expect(view.getByText("Not checked: trusted=yes")).toBeVisible();
    await expect(view.getByText("Needs one, which was not collected")).toBeVisible();

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 14 items, 5 findings")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/package-audit/refresh"]);
});

test("changed programs are looked for on request, and the result says how old it is", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(VIEW);
    const section = page.getByRole("region", { name: "Changed programs and libraries" });
    await expect(section).toContainText("Not checked yet");
    await section.getByRole("button", { name: "Check files" }).click();
    await expect(page.getByText("Files checked, 2 changed")).toBeVisible();
    await expect(section).toContainText("Checked a minute ago · 1 could not be read");
    await expect(section.getByRole("link", { name: "/usr/bin/tar" })).toBeVisible();
    await section.getByPlaceholder("Search path").fill("libz");
    await expect(section.locator("tbody tr")).toHaveCount(1);
    expect(fleet.calls).toEqual(["POST /hosts/host-web/package-audit/check-files"]);
});

test("a number that is not known is not shown as none", async ({ page }) => {
    await fakeFleet(page, { packages: "pacman" });
    await loginAsAdmin(page);
    await page.goto(VIEW);
    const summary = page.getByTestId("host-view-body-package-audit").getByRole("region", { name: "Updates", exact: true });
    await expect(summary).toContainText("Not knownthis package manager does not mark security updates");
    await expect(summary).not.toContainText("None");
});

test("updates that nobody knows about are not reported as none", async ({ page }) => {
    const unknown = "Windows has not searched for updates yet";
    await fakeFleet(page);
    await page.route("**/api/v1/**/hosts/host-ad/package-audit", async (route) => {
        await route.fulfill({ json: { ...noAudit, incomplete_reasons: [`the pending updates are not known: ${unknown}`] } });
    });
    await page.route("**/api/v1/**/hosts/host-ad/package-audit/items?**", (route) => {
        const items = [{ type: "updates", updates: { manager: "windows", unknown, listed: 0, security: "not_known" }, flags: [] }];
        const wanted = new URL(route.request().url()).searchParams.getAll("type").includes("updates") ? items : [];
        return route.fulfill({ json: { ...noAudit, items: wanted, total: wanted.length } });
    });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/package-audit");
    const view = page.getByTestId("host-view-body-package-audit");
    await expect(view.getByRole("region", { name: "Pending updates" })).toContainText("Whether updates are missing is not known");
    await expect(view).not.toContainText("No pending updates found");
    await expect(view.getByRole("region", { name: "Coverage" })).not.toContainText("could be read");
});

test("the live list of updates says how old it is", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-web/packages");
    await page.getByText("Upgradable", { exact: true }).click();
    await expect(page.getByText("The host refreshed its package lists 9 days ago")).toBeVisible();
    await page.getByRole("link", { name: "Updates & trust" }).last().click();
    await expect(page).toHaveURL(VIEW);
});

test("a Windows host has updates with KB numbers, and no repositories, keys or package files", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/package-audit");
    const view = page.getByTestId("host-view-body-package-audit");
    const summary = view.getByRole("region", { name: "Updates", exact: true });
    await expect(summary).toContainText("2 pending");
    await expect(summary).toContainText("Last search5 hours ago");
    await expect(summary).toContainText("Last installation");
    await expect(summary).toContainText("Running: Windows 26100.7171.");
    const updates = view.getByTestId("updates-table").locator("tbody tr");
    await expect(updates).toHaveCount(3);
    await expect(updates.first()).toContainText("Critical · KB5072033");
    await expect(updates.first()).not.toContainText("→");
    for (const name of ["Repositories", "Trusted keys", "Changed programs and libraries"]) {
        await expect(view.getByRole("region", { name })).toHaveCount(0);
    }
    await expect(view.getByRole("region", { name: "Coverage" })).toContainText("Windows was not told to search");
    await view.getByPlaceholder("Search title or KB number").fill("KB890830");
    await expect(updates).toHaveCount(1);
});
