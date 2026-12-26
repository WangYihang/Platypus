import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { Page } from "@playwright/test";

import { loginAsAdmin, loginWithForm, openBaselineHost } from "../fixtures/auth";
import { restartBackend, stopBackend } from "../fixtures/backend";
import { backendURL } from "../fixtures/env";
import { openLine } from "../fixtures/line";
import { expect, test } from "../fixtures/test";

// What a server that is stopped as an update stops it does to the pages that use it.
const MiB = 1024 * 1024;
const GRACE_MS = 20_000; // the default

const dock = (page: Page) => page.getByTestId("terminal-dock");
const rows = (page: Page) => page.locator(".xterm-rows").filter({ visible: true });

test("two terminals do not hold the stop, and the tab of each leads to a new one", async ({ page }) => {
    test.setTimeout(120_000);
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(rows(page)).toContainText(/[$#]/);
    await page.keyboard.type("seq 1 5000; echo be$((1))fore\n");
    await expect(rows(page)).toContainText("be1fore");
    await page.getByRole("button", { name: "New terminal", exact: true }).click();
    const tabs = dock(page).getByRole("tablist", { name: "Terminals" }).getByRole("tab");
    await expect(tabs).toHaveCount(2);
    await expect(rows(page)).toContainText(/[$#]/);

    const took = await stopBackend();
    expect(took).toBeLessThan(GRACE_MS / 2);
    const strip = dock(page).getByRole("status");
    await expect(strip).toContainText("The server restarted, which ended this terminal. You can open a new one once the server and the host are back.");
    await tabs.first().click();
    await expect(strip).toContainText("The server restarted");
    await expect(rows(page)).toContainText("be1fore");
    const again = strip.getByRole("button", { name: "Open a new terminal" });
    await expect(again).toBeDisabled();

    await restartBackend();
    await expect(again).toBeEnabled({ timeout: 60_000 });
    await again.click();
    await expect(strip).toBeHidden();
    await expect(rows(page)).toContainText(/[$#]/);
    await expect(rows(page)).not.toContainText("be1fore");
    await tabs.last().click();
    await expect(strip).toContainText("The server restarted");
    await again.click();
    await expect(strip).toBeHidden();
    await expect(rows(page)).toContainText(/[$#]/);
    await expect(tabs).toHaveCount(2);

    // The recordings of the first ones were closed, not found broken later.
    const r = await fetch(`${backendURL}/api/v1/projects/default/recordings?limit=4`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    const { items } = (await r.json()) as { items: { id: string; status: string }[] };
    expect(items.map((it) => it.status)).toEqual(["recording", "recording", "completed", "completed"]);
    const cast = await fetch(`${backendURL}/api/v1/projects/default/recordings/${items[3].id}/cast`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    expect(await cast.text()).toMatch(/5000[^]*be1fore/);
});

/** Downloads name of a folder with one file of 48 MiB, with a stop in the middle, over a line of 8 MiB/s. */
async function downloadOverStop(page: Page, name: string, says: string) {
    // It would outlast any grace; the test need not.
    await stopBackend();
    await restartBackend({ PLATYPUS_SHUTDOWN_GRACE: "1s" });
    const dir = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-stop-"));
    const src = path.join(dir, "folder", "big.bin");
    mkdirSync(path.dirname(src));
    writeFileSync(src, randomBytes(48 * MiB));
    const line = await openLine();
    try {
        await loginWithForm(page, line.url);
        await openBaselineHost(page);
        await page.getByRole("button", { name: "Edit path" }).click();
        await page.getByLabel("Go to path").fill(name === "folder" ? dir : path.dirname(src));
        await page.getByLabel("Go to path").press("Enter");
        await page.getByText(name, { exact: true }).click({ button: "right" });

        line.down(8 * MiB);
        const before = line.received();
        const saved = page.waitForEvent("download", { timeout: 90_000 });
        await page.getByRole("menuitem", { name: "Download", exact: true }).click();
        if (name === "folder") await page.getByRole("dialog").getByRole("button", { name: "Download" }).click();
        // An archive comes slower, on a busy machine below 1 MiB/s. It starts again anyway.
        const underWay = name === "folder" ? 2 * MiB : 12 * MiB;
        await expect.poll(() => line.received() - before, { intervals: [50] }).toBeGreaterThan(underWay);
        await stopBackend();
        await expect(page.getByText(says)).toBeVisible();
        const row = page.getByTestId("transfers-drawer-row").first();
        // Only of this download: the list has those of other tests too.
        await row.evaluate((el, dir) => {
            const said = ((window as { said?: string[] }).said = []) as string[];
            const list = el.parentElement!;
            const now = () => [...list.children].map((r) => r.textContent).filter((text) => text.includes(dir));
            new MutationObserver(() => said.push(...now())).observe(list, { childList: true, subtree: true, characterData: true });
        }, dir);
        await expect(row).toContainText("Waiting for the connection");
        await expect(row).not.toContainText("Stalled");
        await restartBackend();
        const file = await (await saved).path();
        await expect(page.getByText(says)).toBeHidden();
        const said = await page.evaluate(() => (window as { said?: string[] }).said!);
        return { content: readFileSync(src), file, received: line.received() - before, said: said.join("\n") };
    } finally {
        line.close();
        rmSync(dir, { recursive: true, force: true });
    }
}

test("a download goes on after the server was stopped and started", async ({ page }) => {
    test.setTimeout(120_000);
    const { content, file, received, said } = await downloadOverStop(page, "big.bin", "The download of big.bin goes on when it is back.");
    expect(content.equals(readFileSync(file))).toBe(true);
    expect(said).toContain("100%");
    expect(said).not.toMatch(/failed|canceled/);
    // What had arrived was not sent again.
    expect(received).toBeLessThan(48 * MiB + 6 * MiB);
});

test("an archive starts again after the server was stopped and started", async ({ page }) => {
    test.setTimeout(120_000);
    // Without the dialog of the system, which no test can answer.
    await page.addInitScript(() => delete (window as { showSaveFilePicker?: unknown }).showSaveFilePicker);
    const { content, file } = await downloadOverStop(page, "folder", "The download of folder.tar.gz starts again when it is back.");
    // Nothing of the first try is in it.
    expect(content.equals(execFileSync("tar", ["-xzOf", file, "folder/big.bin"], { maxBuffer: 64 * MiB }))).toBe(true);
});
