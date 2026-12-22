import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Changes view of a host (#453).
const VIEW = "/projects/default/hosts/host-web/changes";

test("Changes lists what differs, before and after, and leads to the item", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(VIEW);
    const view = page.getByTestId("host-view-body-changes");
    const rows = view.getByTestId("host-changes-table").locator("tbody tr");
    await expect(rows).toHaveCount(11);
    await expect(rows.first()).toContainText("Command, Schedule");
    await expect(rows.first()).toContainText(/Between .+ and /);
    await expect(rows.nth(3)).toContainText("may be older");
    await expect(view).toContainText(/Recorded since \d+ \w+ \d{4}: Autostart/);

    await view.getByRole("button", { name: "Change", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: "Changed" }).click();
    await page.keyboard.press("Escape");
    await expect(page).toHaveURL(/change=changed/);
    await expect(rows).toHaveCount(5);

    await rows.nth(3).click();
    await expect(view).toContainText("The values are not kept.");
    await rows.nth(3).click();
    await rows.first().click();
    await expect(view).toContainText("0 3 * * *");
    await expect(view).toContainText("*/10 * * * *");
    await expect(view).toContainText("--password=correct-horse");
    await view.getByRole("link", { name: "Open Autostart" }).click();
    await expect(page).toHaveURL(/\/autostart\?q=%2Fetc%2Fcron\.d%2Fbackup/);
});

test("a viewer sees that a command changed, not the command", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(VIEW);
    const view = page.getByTestId("host-view-body-changes");
    await expect(view).toContainText("Commands and serial numbers are hidden");
    await view.getByText("Cron job in /etc/cron.d/backup").click();
    await expect(view).toContainText("*/10 * * * *");
    await expect(view.getByText("Hidden", { exact: true })).toHaveCount(2);
    await expect(view).not.toContainText("correct-horse");
});
