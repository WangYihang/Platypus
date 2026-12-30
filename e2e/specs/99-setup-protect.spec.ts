import type { ChildProcess } from "node:child_process";
import { readFileSync, rmSync } from "node:fs";
import * as path from "node:path";

import type { Page } from "@playwright/test";

import { loginAPI, waitForBackend } from "../fixtures/api";
import { spawnBackend } from "../fixtures/backend";
import { ADMIN_PASSWORD, ADMIN_USERNAME, STACK, backendPort, makeTmpdir, serverURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// The setup of a new server offers a second factor (#708). Each test has a
// server of its own. The page is at localhost, where passkeys work with --dev.
const OWN = 60 + STACK;
const url = serverURL(OWN);
const SITE = `http://localhost:${backendPort(OWN)}`;

let server: ChildProcess;
let dir: string;

test.beforeEach(async () => {
    dir = makeTmpdir();
    server = spawnBackend(dir, "ignore", OWN);
    await waitForBackend(url);
});

test.afterEach(async () => {
    const ended = new Promise((resolve) => server.once("exit", resolve));
    server.kill("SIGKILL");
    await ended;
    rmSync(dir, { recursive: true, force: true });
});

async function open(page: Page) {
    await page.route(`${SITE}/**`, async (route) => {
        const answer = await route.fetch({ url: route.request().url().replace(SITE, url), maxRedirects: 0 });
        await route.fulfill({ response: answer });
    });
    await page.routeWebSocket(/^ws:\/\/localhost/, () => {});
    const device = await page.context().newCDPSession(page);
    await device.send("WebAuthn.enable");
    await device.send("WebAuthn.addVirtualAuthenticator", {
        options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
    });
}

/** Creates the first administrator, up to the page that offers a second factor. */
async function setUp(page: Page) {
    const file = path.join(dir, "bootstrap.secret");
    await expect.poll(() => readFileSync(file, { encoding: "utf8", flag: "a+" })).not.toBe("");
    await page.goto(`${SITE}/onboarding`);
    await page.getByTestId("onboarding-get-started").click();
    await page.getByTestId("onboarding-probe").click();
    await page.getByTestId("onboarding-secret").fill(readFileSync(file, "utf8").trim());
    const password = page.locator('input[type="password"]').nth(1);
    await expect(page.getByText("At least 12 characters. Common passwords are not accepted.")).toBeVisible();
    await password.fill("1q2w3e4r5t6y");
    await page.getByRole("button", { name: "Create admin" }).click();
    await expect(page.getByText(/most used ones/)).toBeVisible();
    await password.fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Create admin" }).click();
    await expect(page.getByRole("heading", { name: "Protect the administrator account" })).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Require this of everybody" })).toBeChecked();
}

/** Of whom the server requires a second factor, as this token sees it. */
async function requiredOf(token: string): Promise<unknown> {
    const answer = await fetch(`${url}/api/v1/admin/settings`, { headers: { Authorization: `Bearer ${token}` } });
    if (!answer.ok) return answer.status;
    const { settings } = (await answer.json()) as { settings: { key: string; effective: unknown }[] };
    return settings.find((s) => s.key === "auth.require_second_factor")?.effective;
}

test("Not now with everybody ticked requires nothing, and the password still signs in", async ({ page }) => {
    await open(page);
    await setUp(page);
    await page.getByRole("button", { name: "Not now" }).click();
    await expect(page).toHaveURL(/\/projects/);
    const { access_token: token } = await loginAPI(url, { username: ADMIN_USERNAME, password: ADMIN_PASSWORD });
    expect(await requiredOf(token)).toBe("nobody");
});

test("a passkey is tried before everybody needs one, and signs the administrator in again", async ({ page }) => {
    await open(page);
    await setUp(page);
    await page.getByRole("button", { name: "Continue" }).click();
    await page.getByLabel("Name", { exact: true }).fill("Laptop");
    await page.getByRole("dialog").getByRole("button", { name: "Continue" }).click();
    await expect(page.getByRole("heading", { name: "Try the passkey" })).toBeVisible();
    await page.getByRole("button", { name: "Sign in with a passkey" }).click();
    await expect(page).toHaveURL(/\/projects/);

    await page.evaluate(() => localStorage.removeItem("platypus.sessions"));
    await page.goto(`${SITE}/login`);
    await page.getByRole("button", { name: "Sign in with a passkey" }).click();
    await expect(page).toHaveURL(/\/projects/);
    await page.goto(`${SITE}/admin/protections`);
    await expect(page.getByText("Required of everybody")).toBeVisible();
});
