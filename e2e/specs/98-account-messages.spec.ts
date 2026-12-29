import { confirmIdentity, loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Messages about accounts and rights (#707): a new channel of the server has them, on a phone too, and the page that
// they link to opens their entry.
const headers = { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN!}` };

test("a new channel of the server is told of accounts and rights", async ({ page }) => {
    const name = `Ops ${Date.now().toString(36)}`;
    await page.setViewportSize({ width: 390, height: 844 });
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/channels`);
    await page.getByRole("button", { name: "Add channel" }).click();
    const dialog = page.getByTestId("alert-channel-dialog");
    await dialog.getByLabel(/^Name/).fill(name);
    await dialog.getByLabel(/^URL/).fill("https://hooks.slack.com/services/T0/B0/none");
    await dialog.getByRole("button", { name: /^Accounts and rights All/ }).click();
    await expect(dialog.getByRole("checkbox", { name: "Many failed sign-ins" })).toBeChecked();
    const tooWide = await dialog.evaluate((d) => [...d.querySelectorAll("button, input, p, label")].filter((e) => e.getBoundingClientRect().right > window.innerWidth).length);
    expect(tooWide).toBe(0);
    await dialog.getByRole("button", { name: "Add channel" }).click();
    await expect(dialog).toHaveCount(0);

    const { channels } = (await (await fetch(`${backendURL}/api/v1/admin/alert_channels`, { headers })).json()) as { channels: { id: string; name: string; events: string[] }[] };
    const made = channels.find((c) => c.name === name)!;
    expect(made.events.filter((e) => e.startsWith("account."))).toHaveLength(5);

    // Nobody stops them with a session alone.
    const refused = await fetch(`${backendURL}/api/v1/admin/alert_channels/${made.id}`, { method: "DELETE", headers });
    expect(refused.status).toBe(403);
    await page.reload();
    await page.getByRole("button", { name: `Delete ${name}` }).click();
    await page.getByRole("button", { name: "Delete channel" }).click();
    await expect(page.getByTestId("confirm-identity")).toContainText("stop messages about accounts and rights");
    await confirmIdentity(page);
    await expect(page.getByRole("button", { name: `Delete ${name}` })).toHaveCount(0);
});

test("the activity of the server opens the entry of a message", async ({ page }) => {
    const { items } = (await (await fetch(`${backendURL}/api/v1/activities?scope=global&category=auth&limit=1`, { headers })).json()) as { items: { id: number; action: string }[] };
    const { id, action } = items[0]!;
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/activity?entry=${id}`);
    const entry = page.getByTestId("activity-entry");
    await expect(entry).toContainText(`Entry ${id}`);
    await expect(entry).toContainText(action);
    await entry.getByRole("button", { name: "Close" }).click();
    await expect(entry).toHaveCount(0);
    await page.goto(`${baseURL}/admin/activity?entry=999999999`);
    await expect(page.getByText("This entry is not there any more")).toBeVisible();
});

test("who may not read the activity of the server is not shown it", async ({ page }) => {
    await loginAsMember(page, "operator");
    await page.goto(`${baseURL}/admin/activity?entry=1`);
    await expect(page.getByText(/You need permission to/)).toBeVisible();
    await expect(page.getByTestId("activity-entry")).toHaveCount(0);
});
