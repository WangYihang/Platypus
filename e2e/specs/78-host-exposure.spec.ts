import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Credential files (#478) and Network security (#477) views.
const H = "/projects/default/hosts";

test("Credential files shows who can get at them, and never what is in them", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/credential-files`);
    const view = page.getByTestId("host-view-body-credential-files");
    const rows = view.getByTestId("credential-files-table").locator("tbody tr");

    await expect(rows).toHaveCount(7);
    await expect(rows.nth(0)).toContainText("Anyone can read");
    await expect(rows.nth(2)).toContainText("May hold none");
    await expect(rows.nth(5)).toContainText("System");
    const coverage = view.getByRole("region", { name: "Coverage" });
    await expect(coverage).toContainText("Not listed: 2 empty files");
    await expect(coverage).toContainText("whether a file really holds a credential");
    await view.getByRole("button", { name: /1 place could not be read/ }).click();
    await expect(view.getByText("/home/ada/.gnupg", { exact: false })).toBeVisible();

    // From a finding to its files.
    await view.getByRole("button", { name: /Another user owns/ }).click();
    await view.getByRole("button", { name: "Show the files" }).click();
    await expect(rows).toHaveCount(1);
    await expect(page).toHaveURL(/flags=owned_by_other/);
    await view.getByRole("button", { name: "Clear" }).click();
    await expect(rows).toHaveCount(7);

    await view.getByRole("button", { name: "Kind", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: "Database" }).click();
    await page.keyboard.press("Escape");
    await expect(rows).toHaveCount(1);
    await expect(page).toHaveURL(/kind=database/);
    await rows.first().click();
    await expect(view.getByText("Others kept out by")).toBeVisible();

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 7 files, 4 findings")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/credential-files/refresh"]);

    await view.getByRole("link", { name: "/root/.pgpass" }).click();
    await expect(page).toHaveURL(/\/files\?file=/);
});

test("Network security shows what can be reached and what filters it", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/network-security`);
    const view = page.getByTestId("host-view-body-network-security");
    const listeners = view.getByTestId("listeners-table").locator("tbody tr");
    const certificates = view.getByTestId("certificates-table").locator("tbody tr");

    const firewall = view.getByRole("region", { name: "Firewall" });
    await expect(firewall).toContainText("Blocks what no rule allows");
    await expect(firewall).toContainText("Lets everything in");
    const dns = view.getByRole("region", { name: "DNS" });
    await expect(dns).toContainText("Cloudflare");
    await expect(dns).toContainText("example.com");
    await expect(listeners).toHaveCount(7);
    await expect(listeners.nth(2)).toContainText("Usually Redis");
    await expect(listeners.nth(3)).toContainText("Not known");
    await expect(certificates).toHaveCount(3);
    await expect(certificates.nth(0)).toContainText("Example Internal CA");
    await expect(certificates.nth(1)).toContainText("example.com and 2 more");
    const coverage = view.getByRole("region", { name: "Coverage" });
    await expect(coverage).toContainText("a firewall outside the host");
    await expect(coverage).toContainText("Not listed: 146 files of trusted authorities");

    // From a finding to its rows; each table has filters of its own.
    await view.getByRole("button", { name: /often has no login/ }).click();
    await view.getByRole("button", { name: "Show the listeners" }).click();
    await expect(listeners).toHaveCount(1);
    await view.getByRole("button", { name: /A certificate has expired/ }).click();
    await view.getByRole("button", { name: "Show the certificates" }).click();
    await expect(certificates).toHaveCount(1);
    await expect(listeners).toHaveCount(1);
    await certificates.first().click();
    await expect(view.getByText("CN=intranet.example.com", { exact: true })).toBeVisible();

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 18 items, 5 findings")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/network-security/refresh"]);
    await coverage.getByRole("link", { name: "Firewall" }).click();
    await expect(page).toHaveURL(/host-web\/firewall/);
});
