import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The machines on the networks of the hosts (#490): of the project, and of
// one host.
const PAGE = "/projects/default/inventory/machines";
const HOST = "/projects/default/hosts/host-web/neighbours";

test("the list starts with what has no agent, and a machine can be marked", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(PAGE);
    const table = page.getByTestId("network-machines-table");
    const rows = table.locator("tbody tr");
    await expect(rows).toHaveCount(7);
    await expect(table).toContainText("1 machine that has an agent is left out.");
    await expect(rows.first()).toContainText("Router");
    await expect(rows.filter({ hasText: "192.0.2.51" })).toContainText("Address of a host");
    await expect(rows.filter({ hasText: "192.0.2.51" })).toContainText("web-fra-01");

    await rows.getByText("198.51.100.1", { exact: true }).click();
    await expect(table).toContainText("probably answers for other machines");

    const unknown = rows.filter({ hasText: "192.0.2.31" });
    await unknown.getByRole("button", { name: "Mark as expected" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("What it is").fill("Storage of the backup team");
    await dialog.getByRole("button", { name: "Mark as expected" }).click();
    await expect(unknown).toContainText("Storage of the backup team");
    expect(fleet.calls).toEqual(["PUT /network-machines/00:00:5e:00:53:1f"]);

    await page.getByPlaceholder("Search address, MAC or note").fill("printer");
    await expect(rows).toHaveCount(1);
    await page.goto(`${PAGE}?state=agent`);
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText("Has an agent");
});

test("a viewer reads the list and marks nothing", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(PAGE);
    await expect(page.getByTestId("network-machines-table").locator("tbody tr")).toHaveCount(7);
    await expect(page.getByRole("button", { name: "Mark as expected" })).toHaveCount(0);
});

test("switched off, both pages say so and lead to the settings", async ({ page }) => {
    await fakeFleet(page, { neighbours: false });
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await expect(page.getByText("Neighbours are not collected", { exact: true })).toBeVisible();
    await expect(page.getByText("No machines yet")).toBeVisible();
    await page.getByRole("link", { name: "Open data collection" }).click();
    await expect(page).toHaveURL(/settings\/collection/);

    await page.goto(HOST);
    const view = page.getByTestId("host-view-body-neighbours");
    await expect(view).toContainText("Neighbours are not collected from this host");
    await expect(view.getByRole("button", { name: "Collect now" })).toHaveCount(0);
});

test("a host shows its own neighbours and collects them", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(HOST);
    const view = page.getByTestId("host-view-body-neighbours");
    const rows = view.getByTestId("neighbours-table").locator("tbody tr");
    await expect(rows).toHaveCount(6);
    await expect(rows.filter({ hasText: "192.0.2.11" })).toContainText("cache-fra-01");
    await rows.getByText("192.0.2.140", { exact: true }).click();
    await expect(view).toContainText("Software chose this MAC");
    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 6 machines", { exact: true })).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/neighbours/refresh"]);
});

// The real server and agent. A project does not collect them by itself.
test("nothing is collected until the policy says so", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await expect(page.getByText("Neighbours are not collected", { exact: true })).toBeVisible();
    await page.goto("/projects/default/settings/collection");
    await expect(page.getByRole("checkbox", { name: /^Neighbours/ })).not.toBeChecked();
});
