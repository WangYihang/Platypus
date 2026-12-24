import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// What is broken on the hosts of a project (#581).
const PAGE = "/projects/default/inventory/problems";

test("the worst comes first, says what to do, and can be marked as expected", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(PAGE);
    const table = page.getByTestId("problems-table");
    const rows = table.locator("tbody tr");
    await expect(rows).toHaveCount(6);
    await expect(rows.first()).toContainText("High");
    await expect(page.getByTestId("problems-coverage")).toContainText("never checked on 3 hosts, so nothing is known there");

    const raid = rows.filter({ hasText: "A RAID is missing a disk" });
    await raid.getByText("A RAID is missing a disk").click();
    await expect(table).toContainText("mdadm --detail");

    await raid.getByRole("button", { name: "Mark as expected" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Why").fill("New disk is ordered");
    await dialog.getByRole("button", { name: "Mark as expected" }).click();
    await expect(raid).toHaveCount(0);
    await page.getByRole("checkbox", { name: "Show 1 expected" }).click();
    await expect(raid).toContainText("New disk is ordered");
    await raid.getByRole("button", { name: "Not expected any more" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Remove mark" }).click();
    await expect(raid.getByRole("button", { name: "Mark as expected" })).toBeVisible();
    expect(fleet.calls).toEqual(["PUT /problems/expected", "DELETE /problems/expected"]);

    await rows.filter({ hasText: "A disk is offline" }).getByRole("link", { name: "cache-fra-01" }).click();
    await expect(page).toHaveURL(/hosts\/host-cache\/hardware/);
});

test("the overview and the host's page name what is broken, and lead to it", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/overview");
    const row = page.getByTestId("attention-problems");
    await expect(row).toContainText("5 problems on the hosts");
    await expect(row).toContainText("A RAID is missing a disk on web-fra-01");
    await row.getByRole("link", { name: "View problems" }).click();
    await expect(page.getByTestId("problems-table").locator("tbody tr")).toHaveCount(5);

    await page.goto("/projects/default/hosts/host-web/info");
    const problems = page.getByTestId("host-problems");
    await expect(problems.getByRole("listitem")).toHaveCount(3);
    await problems.getByRole("link", { name: "A RAID is missing a disk" }).click();
    await expect(page).toHaveURL(/hosts\/host-web\/hardware/);
});

test("a viewer reads the list and marks nothing", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(PAGE);
    await expect(page.getByTestId("problems-table").locator("tbody tr")).toHaveCount(6);
    await expect(page.getByRole("button", { name: "Mark as expected" })).toHaveCount(0);
});

test("the details are Chinese in Chinese", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.evaluate(() => localStorage.setItem("platypus.lang", "zh-CN"));
    await page.goto(PAGE);
    const table = page.getByTestId("problems-table");
    await expect(table).toContainText("md0（raid1）：缺少 1 块磁盘");
    await expect(table).toContainText("backup-db.service：退出码 1");
    await expect(table).toContainText("只有 2 MiB，之前的 5 个约为 840 MiB。");
});
