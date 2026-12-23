import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// What uses the space of a file system (#582).
const PAGE = "/projects/default/hosts/host-web/disk-space";

test("the last result says what fills the disk, and a new search replaces it", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(PAGE);
    await expect(page.getByText(/took 11s/)).toBeVisible();

    const largest = page.getByRole("region", { name: "Largest first" });
    for (const name of ["var", "log", "app"]) await largest.getByRole("button", { name: `Entries of ${name}`, exact: true }).click();
    await expect(largest.getByRole("link", { name: "debug.log" })).toBeVisible();
    await expect(page.getByTestId("disk-space-deleted-table")).toContainText("tomcat.service");

    await page.getByRole("button", { name: "Search again" }).click();
    await expect(page.getByText(/took 13s/)).toBeVisible();

    await page.getByTestId("disk-space-files-table").getByRole("link", { name: "/var/log/app/debug.log" }).click();
    await expect(page).toHaveURL(/hosts\/host-web\/files\?file=%2Fvar%2Flog%2Fapp%2Fdebug\.log/);
});

test("who may not read files has no such page", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto("/projects/default/hosts/host-web/info");
    await expect(page.getByTestId("host-view-hardware")).toBeVisible();
    await expect(page.getByTestId("host-view-disk-space")).toHaveCount(0);
});
