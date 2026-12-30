import type { Page } from "@playwright/test";

import { postJSON } from "../fixtures/api";
import { confirmIdentity, fillLogin, loginAsAdmin, postAsAdmin } from "../fixtures/auth";
import { ADMIN_PASSWORD, backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";
import { appCode } from "../fixtures/totp";

// The second factor (#610), with an "app" that computes its codes itself.

async function newUser(role: string): Promise<string> {
    const username = `factor-${role}-${Date.now().toString(36)}`;
    await postAsAdmin("/api/v1/users", { username, password: ADMIN_PASSWORD, role });
    return username;
}

/** A new administrator, whom no token may make. */
async function newAdmin(page: Page): Promise<string> {
    const username = `factor-admin-${Date.now().toString(36)}`;
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/users`);
    await page.getByRole("button", { name: "New user" }).click();
    await page.getByRole("radio", { name: "Set a password myself" }).click();
    await page.getByLabel("Username", { exact: true }).fill(username);
    await page.getByLabel("Initial password").fill(ADMIN_PASSWORD);
    await page.getByRole("combobox", { name: "Global role" }).click();
    await page.getByRole("option", { name: "Admin", exact: true }).click();
    await page.getByRole("button", { name: "Create", exact: true }).click();
    await confirmIdentity(page);
    await expect(page.getByText(`Created ${username}`)).toBeVisible();
    await signOut(page);
    return username;
}

async function signIn(page: Page, username: string) {
    await page.goto(`${baseURL}/login`);
    await fillLogin(page, username);
}

const signOut = (page: Page) => page.evaluate(() => localStorage.removeItem("platypus.sessions"));

/** Finishes the setup that is open. Answers the key and the recovery codes. */
async function setUp(page: Page) {
    const key = await page.getByTestId("second-factor-key").innerText();
    await expect(page.getByRole("img", { name: "QR code for the authenticator app" })).toBeVisible();
    await page.getByLabel("Enter the 6 digits that the app shows").fill(appCode(key));
    await page.getByRole("button", { name: "Turn on" }).click();
    const items = page.getByTestId("recovery-codes").getByRole("listitem");
    await expect(items).toHaveCount(10);
    const codes = await items.allInnerTexts();
    await page.getByRole("button", { name: "I have saved this" }).click();
    return { key, codes };
}

test("sign in with a code of the app, then with a recovery code", async ({ page }) => {
    const username = await newUser("viewer");
    await signIn(page, username);
    await expect(page).toHaveURL(/\/projects/);
    await page.goto(`${baseURL}/account/sign-in`);
    await page.getByRole("button", { name: "Set up" }).click();
    await page.getByLabel("Enter your current password").fill(ADMIN_PASSWORD);
    const { key, codes } = await setUp(page);
    await expect(page.getByText("10 are left.")).toBeVisible();

    await signOut(page);
    await signIn(page, username);
    const code = page.getByLabel("Code", { exact: true });
    await code.fill("000000");
    await page.getByRole("button", { name: "Log in" }).click();
    await expect(page.getByText(/^Wrong code/)).toBeVisible();
    // The setup used the code of now.
    await code.fill(appCode(key, 1));
    await page.getByRole("button", { name: "Log in" }).click();
    await expect(page).toHaveURL(/\/projects/);
    await expect(page.getByText("1 wrong code since your last sign-in")).toBeVisible();

    await signOut(page);
    await signIn(page, username);
    await code.fill(codes[0]!);
    await code.press("Enter");
    await expect(page.getByText("You used a recovery code. 9 are left")).toBeVisible();
    await page.getByRole("button", { name: "Open sign-in settings" }).click();
    await expect(page).toHaveURL(/\/account\/sign-in$/);
});

test("requiring it leads others to the setup, and an administrator helps after a lost phone", async ({ page }) => {
    const [admin, viewer] = [await newAdmin(page), await newUser("viewer")];
    const setting = page.getByTestId("setting-auth.require_second_factor");
    const require = async (who: string) => {
        await setting.getByRole("combobox").click();
        await page.getByRole("option", { name: who }).click();
    };
    const save = async () => {
        const saved = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().endsWith("/auth.require_second_factor"));
        await page.locator("[data-slot=card]").filter({ has: setting }).getByRole("button", { name: "Save" }).click();
        expect((await saved).status()).toBe(204);
    };

    await signIn(page, admin);
    await expect(page).toHaveURL(/\/projects/);
    await page.goto(`${baseURL}/admin/settings`);
    await require("Everybody");
    await setting.getByRole("link", { name: "your own second factor" }).click();
    await page.getByRole("button", { name: "Set up" }).click();
    await page.getByLabel("Enter your current password").fill(ADMIN_PASSWORD);
    const { codes } = await setUp(page);
    await page.goto(`${baseURL}/admin/settings`);
    await require("Everybody");
    await expect(setting.getByText(/users have none/)).toBeVisible();
    await save();
    try {
        const other = await page.context().browser()!.newContext({ ignoreHTTPSErrors: true });
        const theirs = await other.newPage();
        await signIn(theirs, viewer);
        await expect(theirs.getByRole("heading", { name: "Set up a second factor first" })).toBeVisible();
        await setUp(theirs);
        await expect(theirs).toHaveURL(/\/projects/);
        await expect(theirs.getByRole("heading", { name: "Set up a second factor first" })).toBeHidden();
        await other.close();
    } finally {
        await page.goto(`${baseURL}/admin/settings`);
        await require("Nobody");
        await save();
    }

    await page.goto(`${baseURL}/admin/users?second_factor=on`);
    const row = page.getByRole("row").filter({ hasText: viewer });
    await row.getByRole("button", { name: "Remove second factor" }).click();
    await expect(page.getByText(`First make sure that it is really ${viewer} who asks`)).toBeVisible();
    await page.getByRole("button", { name: "Remove", exact: true }).click();
    await confirmIdentity(page, ADMIN_PASSWORD, codes[3]);
    await expect(row).toBeHidden();
    // To make another administrator takes the password and a code.
    await page.goto(`${baseURL}/admin/users`);
    await page.getByRole("combobox", { name: `Role of ${viewer}` }).click();
    await page.getByRole("option", { name: "Admin", exact: true }).click();
    await confirmIdentity(page, ADMIN_PASSWORD, codes[1]);
    await expect(page.getByText(`Updated ${viewer} role`)).toBeVisible();
    // To take the rights away takes them again.
    await page.getByRole("combobox", { name: `Role of ${viewer}` }).click();
    await page.getByRole("option", { name: "Viewer", exact: true }).click();
    await confirmIdentity(page, ADMIN_PASSWORD, codes[2]);
    await expect(page.getByRole("combobox", { name: `Role of ${viewer}` })).toHaveText("Viewer");
    // One's own takes the same.
    await expect(page.getByRole("row").filter({ hasText: admin }).getByRole("button", { name: "Remove second factor" })).toHaveCount(0);

    await page.goto(`${baseURL}/account/sign-in`);
    await page.getByRole("button", { name: "Turn off" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Turn off" }).click();
    await confirmIdentity(page, ADMIN_PASSWORD, codes[0]);
    await expect(page.getByRole("button", { name: "Set up" })).toBeVisible();
});
