import { execFileSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { type Page, test as unwatched } from "@playwright/test";

import { listProjects, postJSON } from "../fixtures/api";
import { fillLogin, loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { ADMIN_PASSWORD, backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// File transfer with the real sz and rz of the package lrzsz (#488), in a
// terminal of the real agent.
const rows = (page: Page) => page.locator(".xterm-rows").first();
const panel = (page: Page) => page.getByRole("dialog", { name: "File transfer" });
const button = (page: Page, name: string) => panel(page).getByRole("button", { name, exact: true });
const digest = (file: string) => createHash("sha256").update(readFileSync(file)).digest("hex");

function installed(command: string): boolean {
    try {
        execFileSync("which", [command], { stdio: "ignore" });
        return true;
    } catch {
        return false;
    }
}
test.skip(!installed("sz") || !installed("rz"), "needs the package lrzsz");

let dir = "";
test.beforeEach(() => {
    dir = realpathSync(mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-rzsz-")));
});
test.afterEach(() => rmSync(dir, { recursive: true, force: true }));

function makeFile(name: string, size: number): string {
    const file = path.join(dir, name);
    writeFileSync(file, randomBytes(size));
    return file;
}

async function openTerminal(page: Page) {
    await openBaselineHost(page);
    const open = page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true });
    await expect(open).toBeEnabled({ timeout: 15_000 });
    await open.click();
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });
    await run(page, `cd ${dir} && clear`);
}

async function run(page: Page, command: string) {
    await page.keyboard.type(`${command}\n`);
}

// The shell takes commands again, with the keyboard where it was.
async function expectUsable(page: Page) {
    await expect(panel(page)).toHaveCount(0, { timeout: 15_000 });
    await run(page, "echo usable-$((40+2))");
    await expect(rows(page)).toContainText("usable-42", { timeout: 10_000 });
}

async function lastTransfers(): Promise<{ direction: string; status: string; paths: string[] }[]> {
    const r = await fetch(`${backendURL}/api/v1/projects/default/transfers?limit=5`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    return ((await r.json()) as { items: { direction: string; status: string; paths: string[] }[] }).items;
}

test.describe("as an admin", () => {
    test.beforeEach(async ({ page }) => {
        await loginAsAdmin(page);
        await openTerminal(page);
    });

    test("sz saves files in the browser", async ({ page }) => {
        const [a, b] = [makeFile("report one.bin", 300_000), makeFile("b.txt", 10)];
        await run(page, "sz *");
        await expect(panel(page)).toContainText("Save b.txt (10 B)?", { timeout: 15_000 });
        const downloads: Promise<{ name: string; hash: string }>[] = [];
        page.on("download", (d) =>
            downloads.push(d.path().then((p) => ({ name: d.suggestedFilename(), hash: digest(p) }))),
        );
        await button(page, "Save").click();
        await expect(rows(page)).toContainText("[report one.bin, 293.0 KiB: downloaded]", { timeout: 15_000 });
        await expect.poll(() => downloads.length).toBe(2);
        expect(await Promise.all(downloads)).toEqual([
            { name: "b.txt", hash: digest(b) },
            { name: "report one.bin", hash: digest(a) },
        ]);
        await expectUsable(page);
        expect((await lastTransfers())[0]).toMatchObject({
            direction: "download",
            status: "done",
            paths: ["report one.bin"],
        });
    });

    test("rz puts chosen files on the host", async ({ page }) => {
        const data = [randomBytes(300_000), randomBytes(10), Buffer.alloc(0)];
        const names = ["ünï côde.bin", "b.txt", "zero.bin"];
        await run(page, "rz");
        await expect(panel(page)).toContainText("The host is waiting for files.", { timeout: 15_000 });
        const chooser = page.waitForEvent("filechooser");
        await button(page, "Choose files…").click();
        await (await chooser).setFiles(
            names.map((name, i) => ({ name, mimeType: "application/octet-stream", buffer: data[i] })),
        );
        await expect(rows(page)).toContainText("[zero.bin, 0 B: uploaded]", { timeout: 15_000 });
        await expectUsable(page);
        names.forEach((name, i) => expect(readFileSync(path.join(dir, name)).equals(data[i])).toBe(true));
    });

    test("50 MB go both ways", async ({ page }) => {
        test.setTimeout(180_000);
        const file = makeFile("big.bin", 50_000_000);
        await run(page, "sz big.bin");
        const download = page.waitForEvent("download", { timeout: 90_000 });
        await button(page, "Save").click({ timeout: 15_000 });
        await expect(panel(page).getByRole("progressbar")).toBeVisible();
        const saved = await (await download).path();
        expect(digest(saved)).toBe(digest(file));
        await expectUsable(page);

        await run(page, "mkdir up && cd up && rz");
        const chooser = page.waitForEvent("filechooser");
        await button(page, "Choose files…").click({ timeout: 15_000 });
        await (await chooser).setFiles(file);
        await expect(rows(page)).toContainText("[big.bin, 47.7 MiB: uploaded]", { timeout: 90_000 });
        expect(digest(path.join(dir, "up", "big.bin"))).toBe(digest(file));
        await expectUsable(page);
    });

    test("cancel leaves a shell that works", async ({ page }) => {
        makeFile("big.bin", 50_000_000);
        // The question, with Escape.
        await run(page, "sz big.bin");
        await expect(panel(page)).toBeFocused({ timeout: 15_000 });
        await page.keyboard.press("Escape");
        await expect(rows(page)).toContainText("[file transfer canceled]");
        await expectUsable(page);

        // In the middle of a file.
        await run(page, "clear; sz big.bin");
        await button(page, "Save").click({ timeout: 15_000 });
        await expect(panel(page).getByRole("progressbar")).toBeVisible();
        await button(page, "Cancel").click();
        await expect(rows(page)).toContainText("[file transfer canceled]");
        await expectUsable(page);
        expect((await lastTransfers())[0]).toMatchObject({ direction: "download", status: "canceled" });

        // rz, with Ctrl+C in the terminal.
        await run(page, "clear; rz");
        await expect(panel(page)).toBeVisible({ timeout: 15_000 });
        await page.locator(".xterm-screen").click({ position: { x: 20, y: 20 } });
        await page.keyboard.press("Control+c");
        await expect(rows(page)).toContainText("[file transfer canceled]");
        await expectUsable(page);
    });

    test("a header in a log starts nothing, and two commands on a line both work", async ({ page }) => {
        writeFileSync(path.join(dir, "capture.log"), "before\r\n**\x18B00000000000000\r\nafter\r\n");
        makeFile("a.txt", 10);
        await run(page, "sleep 1; cat capture.log");
        await page.keyboard.type("echo ty"); // before the header arrives
        await expect(rows(page)).toContainText("before");
        await run(page, "ped-$((40+1))"); // while the server probes
        await expect(rows(page)).toContainText("typed-41", { timeout: 5_000 });
        await expect(rows(page)).toContainText("after");
        await expect(panel(page)).toHaveCount(0);

        await run(page, "clear; sz a.txt; sz a.txt");
        for (let i = 0; i < 2; i++) {
            await expect(panel(page)).toContainText("Save a.txt", { timeout: 15_000 });
            const download = page.waitForEvent("download");
            await button(page, "Save").click();
            await download;
        }
        await expectUsable(page);
        await expect(rows(page)).not.toContainText("B0000");
    });

    test("an sz that starts after a header in a log is offered once Enter is pressed", async ({ page }) => {
        writeFileSync(path.join(dir, "capture.log"), "**\x18B00000000000000\r\n");
        makeFile("a.txt", 10);
        await run(page, "clear; cat capture.log; sleep 5; sz a.txt");
        await page.waitForTimeout(7_000); // sz has started, and nothing is offered
        await expect(panel(page)).toHaveCount(0);
        await page.keyboard.press("Enter");
        await expect(panel(page)).toContainText("Save a.txt", { timeout: 20_000 }); // sz repeats its start
        const download = page.waitForEvent("download");
        await button(page, "Save").click();
        await download;
        await expectUsable(page);
    });

    test("the code for transfers is loaded with the first one", async ({ page }) => {
        makeFile("a.txt", 10);
        const loaded: string[] = [];
        page.on("request", (r) => loaded.push(r.url()));
        await expectUsable(page);
        const transferCode = () => loaded.filter((u) => /\/(transfer|TransferPanel)-[^/]*\.js$/.test(u)).length;
        expect(transferCode()).toBe(0);
        await run(page, "sz a.txt");
        await expect(panel(page)).toBeVisible({ timeout: 15_000 });
        expect(transferCode()).toBe(2);
        await button(page, "Cancel").click();
        await expectUsable(page);
    });
});

// Not with the console watcher: such a user's pages log their refusals.
unwatched("without files:read and files:write a terminal transfers nothing", async ({ page }) => {
    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const project = (await listProjects(backendURL, token)).find((p) => p.slug === "default")!;
    const name = `shell-only-${Date.now().toString(36)}`;
    await postJSON(
        `${backendURL}/api/v1/admin/roles`,
        { slug: name, name, is_project: true, permissions: ["projects:read", "hosts:read", "hosts:exec"] },
        token,
    );
    await postJSON(
        `${backendURL}/api/v1/users`,
        { username: name, password: ADMIN_PASSWORD, role: "viewer", projects: [{ project_id: project.id, role: name }] },
        token,
    );
    await page.goto(`${baseURL}/login`);
    await fillLogin(page, name, ADMIN_PASSWORD);
    await expect(page).toHaveURL(/\/projects/, { timeout: 15_000 });
    await openTerminal(page);

    makeFile("a.txt", 10);
    await run(page, "sz a.txt");
    await expect(rows(page)).toContainText("[download refused: needs the permission files:read]", { timeout: 15_000 });
    await expectUsable(page);
    await run(page, "clear; rm a.txt; rz");
    await expect(rows(page)).toContainText("[upload refused: needs the permission files:write]", { timeout: 15_000 });
    await expectUsable(page);
    expect(existsSync(path.join(dir, "a.txt"))).toBe(false);
});
