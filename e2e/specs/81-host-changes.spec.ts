import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// Changes (#453) and Sessions of a host are sources of its timeline (#468).
// Their old addresses lead there.
const HOST = "/projects/default/hosts/host-web";

test("the old address of Changes has the changes, with the filters it had", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${HOST}/changes?kind=autostart&q=cron`);
    await expect(page).toHaveURL(`${HOST}/timeline?kind=autostart&q=cron&source=changes`);
    const view = page.getByTestId("host-view-body-timeline");
    const details = view.getByRole("button", { name: "Details" });
    await expect(details).toHaveCount(1);
    await expect(view.getByText("Changed: Cron job in /etc/cron.d/backup")).toBeVisible();

    await page.goto(`${HOST}/changes?kind=environment&change=changed`);
    await expect(details).toHaveCount(1);
    await details.click();
    await expect(view.getByText("The values are not kept.")).toBeVisible();

    await page.goto(`${HOST}/changes`);
    await expect(details).toHaveCount(11);
    await view.getByRole("button", { name: "Filter", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: "Removed" }).click();
    await page.keyboard.press("Escape");
    await expect(page).toHaveURL(/change=removed/);
    await expect(details).toHaveCount(1);
});

test("the sessions are one click away: each apart, and which is live", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${HOST}/info`);
    await page.getByRole("link", { name: "2 live sessions" }).click();
    await expect(page).toHaveURL(`${HOST}/timeline?source=connections`);
    const view = page.getByTestId("host-view-body-timeline");
    await expect(view.getByRole("button", { name: "Details" })).toHaveCount(3);
    await expect(view.getByText("live", { exact: true })).toHaveCount(1);
    await view.getByText("Agent connected from 192.0.2.10:41112").first().click();
    for (const text of ["platypus.example.com:9443", "v2.0.0", "s2"]) await expect(view.getByText(text, { exact: true })).toBeVisible();

    await page.goto(`${HOST}/sessions?user=root&q=2.6`);
    await expect(page).toHaveURL(`${HOST}/timeline?q=2.6&source=connections`);
});
