import { type ChildProcess, execFile, spawn } from "node:child_process";
import * as fs from "node:fs";
import { type Server, createServer } from "node:http";
import type { AddressInfo } from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { promisify } from "node:util";

import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID, REPO_ROOT, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Port forwarding (#491), from the switches to a real platypus-cli with the
// command and the code of the page, and curl through its SOCKS proxy.

const SETTINGS = "/projects/default/settings/port-forwarding";
const run = promisify(execFile);

let service: Server;
let port: number;
let cli: ChildProcess | undefined;

async function serverSwitch(value: boolean) {
    const r = await fetch(`${backendURL}/api/v1/admin/settings/tunnels.enabled`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        body: JSON.stringify({ value }),
    });
    expect(r.ok).toBe(true);
}

const listening = (s: Server) => (s.address() as AddressInfo).port;

async function freePort(): Promise<number> {
    const s = createServer().listen(0, "127.0.0.1");
    await new Promise((ok) => s.once("listening", ok));
    const free = listening(s);
    await new Promise((ok) => s.close(ok));
    return free;
}

test.beforeAll(async () => {
    service = createServer((_, res) => res.end("from behind the host")).listen(0, "127.0.0.1");
    await new Promise((ok) => service.once("listening", ok));
    port = listening(service);
});
test.afterAll(async () => {
    await serverSwitch(false);
    service.close();
});
test.afterEach(() => cli?.kill());

// turnOn takes the way through the project's settings.
async function turnOn(page: Page) {
    await page.goto(SETTINGS);
    await expect(page.getByText("Port forwarding is off on this server")).toBeVisible();
    await serverSwitch(true);
    await page.reload();
    await expect(page.getByText("A wide address range can include the cloud's metadata address")).toBeVisible();
    await page.getByRole("switch", { name: "Allow port forwarding" }).click();
    await expect(page.getByRole("switch", { name: "Allow port forwarding" })).toBeChecked();

    const add = async (target: string) => {
        await page.getByRole("textbox", { name: "Target and ports" }).fill(target);
        await page.getByRole("button", { name: "Add", exact: true }).click();
    };
    await add("0.0.0.0/0:80");
    await expect(page.getByText("Includes the cloud's metadata address: gives access")).toBeVisible();
    await page.getByRole("button", { name: "Remove 0.0.0.0/0:80" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
    await expect(page.getByText("0.0.0.0/0:80", { exact: true })).toHaveCount(0);
    await add(`host:${port}`);
    await expect(page.getByRole("list", { name: "Allowed targets" })).toContainText(`host:${port}`);
}

test("a tunnel is opened with the code of the page and ended there", async ({ page }) => {
    await loginAsAdmin(page);
    await turnOn(page);

    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/port-forwarding`);
    await page.getByRole("tab", { name: "SOCKS proxy" }).click();
    await page.getByRole("textbox", { name: "Port on your computer" }).fill(String(await freePort()));
    const command = await page.getByText(/^platypus-cli forward -D/).innerText();

    // The command runs where the certificate was saved.
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-cli-"));
    const download = page.waitForEvent("download");
    await page.getByRole("link", { name: "platypus-ca.pem" }).click();
    await (await download).saveAs(path.join(dir, "platypus-ca.pem"));
    cli = spawn("sh", ["-c", `exec ${command}`], {
        cwd: dir,
        env: { ...process.env, PATH: `${path.join(REPO_ROOT, "build")}:${process.env.PATH}` },
    });
    let said = "";
    cli.stdout!.on("data", (chunk) => (said += chunk));
    cli.stderr!.on("data", (chunk) => (said += chunk));
    const exit = new Promise((ok) => cli!.once("exit", ok));
    await expect.poll(() => said).toContain("Code from the web UI of");

    await page.getByRole("button", { name: "Get a code" }).click();
    await expect(page.getByText(/^Works once, for \d+ more seconds/)).toBeVisible();
    cli.stdin!.write(`${await page.getByTestId("one-time-code").locator("code").innerText()}\n`);
    await expect(page.getByText("The tunnel is open.")).toBeVisible();
    await expect(page.getByTestId("one-time-code")).toHaveCount(0);

    const proxy = /socks5h:\/\/\S+/.exec(said)![0];
    // Without --noproxy a NO_PROXY of the machine sends it past the tunnel.
    const curl = () =>
        run("curl", ["-sS", "--max-time", "10", "--noproxy", "", "--proxy", proxy, `http://localhost:${port}/`]);
    expect((await curl()).stdout).toBe("from behind the host");

    const open = page.getByRole("region", { name: "Open tunnels" });
    await open.getByRole("button", { name: /^End the tunnel of admin/ }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "End" }).click();
    await expect(open.getByText("No open tunnels")).toBeVisible();
    expect(await exit).toBe(1);
    await expect(curl()).rejects.toThrow();
});
