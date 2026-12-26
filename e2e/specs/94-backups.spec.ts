import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// Whether the backups that a project expects are there (#585).
const PAGE = "/projects/default/inventory/backups";
const NOT_RESTORED = "The check only shows that a file is there, not that it can be restored.";

test("the list of checks has the problem first and leads to the host", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/inventory/problems");
    await page.getByRole("link", { name: "Backups", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${PAGE}$`));
    await expect(page.getByText(NOT_RESTORED)).toBeVisible();
    const checks = page.getByTestId("backup-checks");
    const rows = checks.getByRole("button", { expanded: false });
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toContainText(/Database dump.*Problem: 1/);
    await expect(rows.last()).toContainText(/Configuration.*Not checked: 1.*Good: 1/);

    await rows.first().click();
    await checks.getByRole("link", { name: "web-fra-01" }).click();
    await expect(page).toHaveURL(/hosts\/host-web\/backups/);
    const view = page.getByTestId("host-view-body-backups");
    await expect(view.getByText(NOT_RESTORED)).toBeVisible();
    const backup = view.getByTestId("host-backups").getByRole("button", { expanded: false }).first();
    await expect(backup).toContainText(/Problem.*Database dump.*Backup much smaller than before.*2\.0 MiB/);
    await backup.click();
    await expect(view).toContainText("has 2 MiB, the 5 before it about 840 MiB");
    await expect(view.getByRole("region", { name: "History" }).getByRole("listitem")).toHaveCount(3);
    await view.getByRole("button", { name: "Check now" }).click();
    await expect(page.getByText("Looked at 2 backups")).toBeVisible();
});

test("a new check says which hosts it applies to before it is saved", async ({ page }) => {
    const fleet = await fakeFleet(page, { empty: true });
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await expect(page.getByText("No backup is checked yet")).toBeVisible();
    await expect(page.getByText(NOT_RESTORED)).toBeVisible();
    await page.getByRole("button", { name: "Add check" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByTestId("backup-check-hosts")).toHaveText("Applies to 2 hosts: web-fra-01 and cache-fra-01");

    await dialog.getByLabel("What to look at").click();
    await page.getByRole("option", { name: "Borg, last run" }).click();
    await expect(dialog.getByLabel(/^Path/)).toHaveValue("/root/.cache/borg/*/files");
    await expect(dialog.getByText("the last run of borg create")).toBeVisible();
    await expect(dialog.getByLabel("Minimum size")).toHaveCount(0);
    await dialog.getByLabel(/^Name/).fill("Borg");
    await dialog.getByLabel("Only hosts with the tag").fill("role=db");
    await expect(dialog.getByText("No host has this tag now")).toBeVisible();
    await dialog.getByLabel("Only hosts with the tag").fill("role=cache");
    await expect(dialog.getByTestId("backup-check-hosts")).toHaveText("Applies to 1 host: cache-fra-01");
    await dialog.getByRole("button", { name: "Save check" }).click();

    const row = page.getByTestId("backup-checks").getByRole("button", { expanded: false });
    await expect(row).toContainText(/Borg.*Not looked at yet: 1/);
    await row.click();
    await expect(page.getByText("1 host with the tag role=cache")).toBeVisible();
    await page.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await expect(page.getByText("No backup is checked yet")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /inventory/backup-checks", "DELETE /inventory/backup-checks/new"]);
});

test("a viewer sees the checks and changes none", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(PAGE);
    await page.getByTestId("backup-checks").getByRole("button", { expanded: false }).first().click();
    await expect(page.getByRole("link", { name: "web-fra-01" })).toBeVisible();
    for (const name of ["Add check", "Edit", "Delete"]) await expect(page.getByRole("button", { name })).toHaveCount(0);
});

test("the real server keeps a check and takes back a bad path", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await page.getByRole("button", { name: "Add check" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(/^Name/).fill("e2e dump");
    await dialog.getByLabel(/^Path/).fill("~/dumps/*");
    await dialog.getByRole("button", { name: "Save check" }).click();
    await expect(dialog.getByRole("alert").filter({ hasText: "home" })).toBeVisible();
    await dialog.getByLabel(/^Path/).fill("/root/dumps/*");
    await dialog.getByRole("button", { name: "Save check" }).click();
    const row = page.getByRole("button", { name: /e2e dump/ });
    await expect(row).toBeVisible();
    await row.click();
    await page.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await expect(row).toHaveCount(0);
});
