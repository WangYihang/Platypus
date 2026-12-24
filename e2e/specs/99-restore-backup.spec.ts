import type { ChildProcess } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import type { Page } from "@playwright/test";

import { launch } from "../fixtures/agent";
import { agentTrustEnv, bootstrapAdmin, getInstallTrust, issuePAT, listProjectHosts, listProjects, loginAPI, waitForBackend } from "../fixtures/api";
import { spawnBackend } from "../fixtures/backend";
import { ADMIN_PASSWORD, ADMIN_USERNAME, BACKEND_HOST, STACK, backendPort, makeTmpdir, serverURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Two servers of its own, one after the other at the same address.
const OWN = 40 + STACK;
const url = serverURL(OWN);
const PASSWORD = "correct horse battery";

// The restored server keeps its process id. Its pid file is in the data, and
// so is that of the old server afterwards.
let server: ChildProcess | undefined;

async function stopServer() {
    if (!server || server.exitCode !== null || server.signalCode) return;
    const ended = new Promise((resolve) => server!.once("exit", resolve));
    server.kill("SIGKILL");
    await ended;
}

async function startServer(dir: string): Promise<string> {
    server = spawnBackend(dir, "ignore", OWN);
    await waitForBackend(url);
    const file = path.join(dir, "bootstrap.secret");
    await expect.poll(() => readFileSync(file, { encoding: "utf8", flag: "a+" })).not.toBe("");
    return readFileSync(file, "utf8").trim();
}

async function signIn(page: Page) {
    await page.goto(`${url}/login`);
    await page.getByLabel("Username").fill(ADMIN_USERNAME);
    await page.getByLabel("Password").fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Log in", exact: true }).last().click();
    await expect(page).not.toHaveURL(/login/);
}

async function makeBackup(page: Page, to: string) {
    await page.goto(`${url}/admin/server`);
    await page.getByRole("button", { name: "Back up now" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(/^Password for the backup/).fill(PASSWORD);
    await dialog.getByLabel(/^Repeat the password/).fill(PASSWORD);
    await dialog.getByLabel(/^Password of your account/).fill(ADMIN_PASSWORD);
    await dialog.getByRole("button", { name: "Back up", exact: true }).click();
    await expect(page.getByText(/The backup is ready/)).toBeVisible();
    await page.getByRole("button", { name: "Download" }).click();
    await dialog.getByLabel(/^Password of your account/).fill(ADMIN_PASSWORD);
    const download = page.waitForEvent("download");
    await dialog.getByRole("button", { name: "Download" }).click();
    await (await download).saveAs(to);
}

// A new server takes over from the one that the backup is of (#643).
test("restores a backup at the first setup, and the agent comes back", async ({ browser }) => {
    test.setTimeout(120_000);
    const old = makeTmpdir();
    const fresh = makeTmpdir();
    const home = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-agent-"));
    const file = path.join(old, "downloaded.tar.gz.age");
    let agent: ReturnType<typeof launch> | undefined;
    try {
        const { access_token: token } = await bootstrapAdmin(url, { secret: await startServer(old), username: ADMIN_USERNAME, password: ADMIN_PASSWORD });
        await fetch(`${url}/api/v1/admin/settings/enrollment.require_approval`, {
            method: "PUT",
            headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` },
            body: JSON.stringify({ value: false }),
        });
        const [project] = await listProjects(url, token);
        const pat = await issuePAT(url, token, project.id, { description: "restore", ttl_seconds: 3600, max_uses: 1 });
        const trust = agentTrustEnv(await getInstallTrust(url, token));
        agent = launch(["--server", `${BACKEND_HOST}:${backendPort(OWN)}`, "--data-dir", home, pat.token], home, trust, "restored");
        const online = async (session: string) => (await listProjectHosts(url, session, project.id)).map((h) => h.online);
        await expect.poll(() => online(token), { timeout: 30_000 }).toEqual([true]);

        const first = await browser.newContext({ ignoreHTTPSErrors: true });
        const oldPage = await first.newPage();
        await signIn(oldPage);
        await makeBackup(oldPage, file);
        await first.close();
        await stopServer();

        const secret = await startServer(fresh);
        const context = await browser.newContext({ ignoreHTTPSErrors: true });
        const page = await context.newPage();
        await page.goto(`${url}/onboarding`);
        await page.getByTestId("onboarding-get-started").click();
        await page.getByTestId("onboarding-probe").click();
        await page.getByRole("button", { name: "Restore a backup instead" }).click();
        await page.getByLabel(/^Server secret/).fill(secret);
        await page.getByLabel("Backup file").setInputFiles(file);
        await page.getByLabel(/^Password of the backup/).fill("not this one");
        await page.getByRole("button", { name: "Upload and check" }).click();
        await expect(page.getByRole("alert")).toContainText("not the password");
        await page.getByLabel(/^Password of the backup/).fill(PASSWORD);
        await page.getByRole("button", { name: "Go on" }).click();
        await expect(page.getByText("The backup is complete")).toBeVisible();
        await expect(page.locator("dl")).toContainText("Hosts1");
        await page.getByRole("button", { name: "Restore and start again" }).click();
        await expect(page.getByText("The backup is restored")).toBeVisible({ timeout: 40_000 });

        // The accounts are those of the old server, and its agent finds the way back.
        await page.getByRole("button", { name: "To the sign-in" }).click();
        await page.getByTestId("onboarding-username").fill(ADMIN_USERNAME);
        await page.getByTestId("onboarding-password").fill(ADMIN_PASSWORD);
        await page.getByRole("button", { name: "Log in", exact: true }).click();
        await expect(page).toHaveURL(/projects/);
        // The sessions of before have ended.
        const { access_token: again } = await loginAPI(url, { username: ADMIN_USERNAME, password: ADMIN_PASSWORD });
        await expect.poll(() => online(again), { timeout: 60_000 }).toEqual([true]);
        await context.close();
    } finally {
        await agent?.kill();
        await stopServer();
        for (const dir of [old, fresh, home]) rmSync(dir, { recursive: true, force: true });
    }
});
