import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFileChanges } from "../fixtures/file_integrity";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// The watched files of a host and of the project (#466).
const P = "/projects/default";

test("a change shows its lines and is accepted with a note", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/file-integrity`);
    const view = page.getByTestId("host-view-body-file-integrity");
    const rows = view.getByTestId("file-changes-table").locator("tbody tr");
    await expect(rows).toHaveCount(4);
    await expect(rows.first()).toContainText("/etc/sudoers.d/90-deploy");
    await rows.first().click();
    const lines = view.getByRole("region", { name: "Changed lines" });
    await expect(lines).toContainText("deploy ALL=(ALL) NOPASSWD: ALL");
    await rows.first().click();
    await rows.filter({ hasText: "/etc/shadow" }).click();
    await expect(view.getByText("Its content stays on the host")).toBeVisible();
    await expect(lines).toHaveCount(0);

    await view.getByRole("checkbox", { name: "Select /etc/passwd" }).click();
    await page.getByRole("button", { name: "Accept", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Accept /etc/passwd" });
    await dialog.getByLabel("Note").fill("OPS-312");
    await dialog.getByRole("button", { name: "Accept" }).click();
    await expect(page.getByText("1 change accepted")).toBeVisible();
    await expect(rows.filter({ hasText: "/etc/passwd" })).toHaveCount(0);
    expect(fleet.calls).toEqual(["POST /hosts/host-web/file-integrity/accept"]);
});

test("a watched file has its earlier versions", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/file-integrity`);
    const table = page.getByTestId("watched-files-table");
    await table.getByPlaceholder("Search path").fill("passwd");
    await expect(table.locator("tbody tr")).toHaveCount(1);
    await table.locator("tbody tr").first().click();
    await expect(table.getByText("As the first scan found it")).toBeVisible();
    await table.getByRole("button", { name: /Accepted/ }).click();
    await expect(table.getByText("New account for ada, OPS-311")).toBeVisible();
});

test("a viewer sees that a file changed, not how", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(`${P}/hosts/host-web/file-integrity`);
    const view = page.getByTestId("host-view-body-file-integrity");
    await view.getByText("/etc/passwd").first().click();
    await expect(view.getByText("To see the lines you need permission to read files.")).toBeVisible();
    await expect(view.getByRole("checkbox")).toHaveCount(0);
});

test("the same change on many hosts is accepted once", async ({ page }) => {
    await fakeFleet(page);
    const calls = await fakeFileChanges(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/inventory/file-changes`);
    const rows = page.getByTestId("file-groups-table").locator("tbody tr");
    await expect(rows).toHaveCount(3);
    await rows.filter({ hasText: "38 hosts" }).getByRole("button", { name: "Accept" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Accept" }).click();
    await expect(page.getByText("38 changes accepted")).toBeVisible();
    await expect(rows).toHaveCount(2);
    expect(calls).toEqual(['POST /inventory/file-changes/accept {"path":"/etc/ssh/sshd_config.d/50-base.conf","state_hash":"s1","note":""}']);
});

test("an admin adds a path to watch", async ({ page }) => {
    const calls = await fakeFileChanges(page);
    await loginAsAdmin(page);
    await page.goto(`${P}/settings/collection`);
    await page.getByRole("button", { name: "Add path" }).click();
    await page.getByRole("textbox", { name: "Path 2" }).fill("/opt/app/app.conf");
    await page.getByRole("checkbox", { name: "/etc/crontab" }).click();
    await page.getByRole("button", { name: "Save" }).last().click();
    await expect(page.getByText("Watched files saved")).toBeVisible();
    expect(JSON.parse(calls[0]!.replace("PUT /inventory/file-watch ", ""))).toEqual({
        entries: [{ path: "/srv/shop/config/*.yml", severity: "high" }, { path: "/opt/app/app.conf", severity: "high" }],
        disabled: ["/etc/crontab"],
    });
});
