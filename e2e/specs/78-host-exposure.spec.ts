import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Credential files view (#478).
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
