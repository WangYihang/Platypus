import type { Page } from "@playwright/test";

import { postJSON } from "../fixtures/api";
import { confirmIdentity, fillLogin } from "../fixtures/auth";
import { ADMIN_PASSWORD, BACKEND_PORT, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Passkeys (#699), with an authenticator that Chromium simulates. They belong
// to the name in the address bar, so the page comes from the server, at
// localhost, which is allowed with --dev only.

const SITE = `http://localhost:${BACKEND_PORT}`;

/** Gives the page the server at SITE, and a device that is asked for nothing. */
async function open(page: Page) {
    await page.route(`${SITE}/**`, async (route) => {
        const answer = await route.fetch({ url: route.request().url().replace(SITE, backendURL), maxRedirects: 0 });
        await route.fulfill({ response: answer });
    });
    await page.routeWebSocket(/^ws:\/\/localhost/, () => {});
    const device = await page.context().newCDPSession(page);
    await device.send("WebAuthn.enable");
    await device.send("WebAuthn.addVirtualAuthenticator", {
        options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
    });
}

const signOut = (page: Page) => page.evaluate(() => localStorage.removeItem("platypus.sessions"));

test("add a passkey, sign in with it, confirm with it, remove it", async ({ page }) => {
    const username = `passkey-${Date.now().toString(36)}`;
    await postJSON(`${backendURL}/api/v1/users`, { username, password: ADMIN_PASSWORD, role: "viewer" }, process.env.PLATYPUS_E2E_ADMIN_TOKEN!);
    await open(page);
    await page.goto(`${SITE}/login`);
    await fillLogin(page, username, ADMIN_PASSWORD, SITE);
    await expect(page).toHaveURL(/\/projects/);
    await page.goto(`${SITE}/account/sign-in`);
    await page.getByRole("button", { name: "Add passkey" }).click();
    await page.getByLabel("Name", { exact: true }).fill("Test device");
    await page.getByRole("button", { name: "Continue" }).click();
    await confirmIdentity(page);
    await expect(page.getByRole("button", { name: "Rename Test device" })).toBeVisible();

    await signOut(page);
    await page.goto(`${SITE}/login`);
    await page.getByRole("button", { name: "Sign in with a passkey" }).click();
    await expect(page).toHaveURL(/\/projects/);

    await page.goto(`${SITE}/account/sign-in`);
    await page.getByRole("button", { name: "Remove Test device" }).click();
    await page.getByRole("button", { name: "Remove", exact: true }).click();
    await page.getByRole("button", { name: "Use a passkey" }).click();
    await expect(page.getByText("Removed Test device")).toBeVisible();
    await expect(page.getByRole("button", { name: "Rename Test device" })).toBeHidden();
});
