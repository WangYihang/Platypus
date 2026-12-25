import { createHash, randomBytes } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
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
const rows = (page: Page) => page.locator(".xterm-rows").first();

test("a terminal does not hold the stop, and its tab leads to a new one", async ({ page }) => {
    test.setTimeout(120_000);
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
    await expect(rows(page)).toContainText(/[$#]/);
    await page.keyboard.type("seq 1 5000; echo be$((1))fore\n");
    await expect(rows(page)).toContainText("be1fore");

    const took = await stopBackend();
    expect(took).toBeLessThan(GRACE_MS / 2);
    const strip = dock(page).getByRole("status");
    await expect(strip).toContainText("The server restarted, which ended this terminal. You can open a new one once the server and the host are back.");
    await expect(rows(page)).toContainText("be1fore");
    const again = strip.getByRole("button", { name: "Open a new terminal" });
    await expect(again).toBeDisabled();

    await restartBackend();
    await expect(again).toBeEnabled({ timeout: 60_000 });
    await again.click();
    await expect(strip).toBeHidden();
    await expect(rows(page)).toContainText(/[$#]/);
    await expect(rows(page)).not.toContainText("be1fore");

    // The recording of the first one was closed, not found broken later.
    const r = await fetch(`${backendURL}/api/v1/projects/default/recordings?limit=2`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    const { items } = (await r.json()) as { items: { id: string; status: string }[] };
    expect(items.map((it) => it.status)).toEqual(["recording", "completed"]);
    const cast = await fetch(`${backendURL}/api/v1/projects/default/recordings/${items[1].id}/cast`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    expect(await cast.text()).toMatch(/5000[^]*be1fore/);
});

test("a download goes on after the server was stopped and started", async ({ page }) => {
    test.setTimeout(120_000);
    // This download would outlast any grace; the test need not.
    await stopBackend();
    await restartBackend({ PLATYPUS_SHUTDOWN_GRACE: "1s" });
    const dir = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-stop-"));
    const src = path.join(dir, "big.bin");
    writeFileSync(src, randomBytes(48 * MiB));
    const line = await openLine();
    try {
        await loginWithForm(page, line.url);
        await openBaselineHost(page);
        await page.getByRole("button", { name: "Edit path" }).click();
        await page.getByLabel("Go to path").fill(dir);
        await page.getByLabel("Go to path").press("Enter");
        await page.getByText("big.bin", { exact: true }).click({ button: "right" });

        line.down(8 * MiB);
        const before = line.received();
        const saved = page.waitForEvent("download", { timeout: 90_000 });
        await page.getByRole("menuitem", { name: "Download", exact: true }).click();
        await expect.poll(() => line.received() - before, { intervals: [50] }).toBeGreaterThan(12 * MiB);
        await stopBackend();
        await expect(page.getByText("The download of big.bin goes on when it is back.")).toBeVisible();
        await restartBackend();
        const file = await (await saved).path();
        expect(createHash("sha256").update(readFileSync(file)).digest("hex")).toBe(createHash("sha256").update(readFileSync(src)).digest("hex"));
        // What had arrived was not sent again.
        expect(line.received() - before).toBeLessThan(48 * MiB + 6 * MiB);
        await expect(page.getByText("goes on when it is back")).toBeHidden();
    } finally {
        line.close();
        rmSync(dir, { recursive: true, force: true });
    }
});
