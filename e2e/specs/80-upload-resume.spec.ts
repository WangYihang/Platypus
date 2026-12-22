import { createHash, randomBytes } from "node:crypto";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { Page } from "@playwright/test";

import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { killBackend, restartBackend } from "../fixtures/backend";
import { type Line, openLine } from "../fixtures/line";
import { expect, test } from "../fixtures/test";

// An upload goes on after what breaks it (#565): the browser talks to the
// server over a slow line that is really cut, and the server is really
// killed. What had arrived is not sent again.
const MiB = 1024 * 1024;
const SIZE = 60 * MiB;
const PART = 8 * MiB;

let dir: string;
let line: Line;
let src: string;
let target: string;

test.beforeEach(async ({ page }) => {
    dir = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-resume-"));
    src = path.join(dir, "big.bin");
    const remote = mkdtempSync(path.join(dir, "host-"));
    target = path.join(remote, "big.bin");
    writeFileSync(src, randomBytes(SIZE));
    line = await openLine(10 * MiB);
    await loginAsAdmin(page, line.url);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Edit path" }).click();
    await page.getByLabel("Go to path").fill(remote);
    await page.getByLabel("Go to path").press("Enter");
    await expect(page.getByTestId("files-breadcrumb-row")).toContainText(path.basename(remote));
});

test.afterEach(() => {
    line.close();
    rmSync(dir, { recursive: true, force: true });
});

async function upload(page: Page) {
    const chooser = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: "Upload", exact: true }).click();
    await (await chooser).setFiles(src);
}

const untilSent = (from: number, bytes: number) =>
    expect.poll(() => line.sent() - from, { timeout: 30_000, intervals: [50] }).toBeGreaterThan(bytes);

const sha256 = (file: string) => createHash("sha256").update(readFileSync(file)).digest("hex");

/** The file is there and whole, and nothing is left beside it. */
async function expectArrived(page: Page) {
    await expect(page.getByText("Uploaded big.bin")).toBeVisible({ timeout: 60_000 });
    expect(sha256(target)).toBe(sha256(src));
    expect(readdirSync(path.dirname(target))).toEqual(["big.bin"]);
    // One transfer, whatever happened to it.
    const row = page.getByTestId("transfers-drawer-row").filter({ hasText: target });
    await expect(row).toHaveCount(1);
    await expect(row).toContainText("done");
}

test("an upload goes on after the connection was cut twice", async ({ page }) => {
    test.setTimeout(120_000);
    const before = line.sent();
    await upload(page);
    await untilSent(before, 20 * MiB);
    await line.cut(500);
    await untilSent(before, 45 * MiB);
    await line.cut(3_000);
    expect(existsSync(target)).toBe(false);
    await expectArrived(page);
    // At most the part under way is sent again, each time.
    expect(line.sent() - before).toBeLessThan(SIZE + 2 * PART + 2 * MiB);
});

test("an upload goes on after the server was killed and started again", async ({ page }) => {
    test.setTimeout(120_000);
    const before = line.sent();
    await upload(page);
    await untilSent(before, 30 * MiB);
    killBackend();
    await page.waitForTimeout(1_500);
    await restartBackend();
    await expectArrived(page);
    expect(line.sent() - before).toBeLessThan(SIZE + PART + 2 * MiB);
});

test("a file that changes meanwhile ends the upload, and says so", async ({ page }) => {
    const before = line.sent();
    await upload(page);
    await untilSent(before, 20 * MiB);
    writeFileSync(src, randomBytes(SIZE));
    await expect(page.getByText(/changed, moved or deleted/)).toBeVisible({ timeout: 30_000 });
    expect(existsSync(target)).toBe(false);
});

test("the page asks before it replaces a file", async ({ page }) => {
    writeFileSync(target, "old");
    await upload(page);
    const dialog = page.getByRole("alertdialog", { name: "Replace big.bin?" });
    await expect(dialog).toContainText("3 B");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByText("Uploaded big.bin")).toBeHidden();
    expect(readFileSync(target, "utf8")).toBe("old");

    await upload(page);
    await dialog.getByRole("button", { name: "Replace" }).click();
    await expectArrived(page);
});
