import { expect, test } from "../fixtures/test";
import { confirmIdentity, loginAsAdmin } from "../fixtures/auth";
import { baseURL } from "../fixtures/env";

// The link of an invitation, from the dialog that shows it once to the account
// that it makes. The address is the server's; the page here is the bundle's.
test("somebody joins with an invitation link", async ({ page, browser }) => {
    const username = `ann-${Date.now().toString(36)}`;
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/users`);
    await page.getByRole("button", { name: "New user" }).click();
    await page.getByLabel("For", { exact: true }).fill(username);
    await page.getByRole("button", { name: "Create link" }).click();
    await confirmIdentity(page);
    const address = await page.getByRole("dialog").locator("code").innerText();
    await page.getByRole("button", { name: "I have saved this" }).click();
    await expect(page.getByTestId("account-links-table").getByText(username)).toBeVisible();

    const other = await (await browser.newContext({ ignoreHTTPSErrors: true })).newPage();
    await other.goto(address);
    await other.getByLabel("Username").fill(username);
    await other.getByLabel("Password", { exact: true }).fill("chosen by ann");
    await other.getByLabel("The password again").fill("chosen by ann");
    await other.getByRole("button", { name: "Create account and log in" }).click();
    await expect(other).toHaveURL(/\/projects/);
    await other.context().close();

    await page.reload();
    await expect(page.getByRole("button", { name: `Projects of ${username}: None` })).toBeVisible();
});
