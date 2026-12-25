import { createHash, randomBytes } from "node:crypto";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { Locator, Page } from "@playwright/test";

import { loginWithForm, openBaselineHost } from "../fixtures/auth";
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
    await loginWithForm(page, line.url);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Edit path" }).click();
    await page.getByLabel("Go to path").fill(remote);
    await page.getByLabel("Go to path").press("Enter");
    await expect(page.getByTestId("files-breadcrumb-row")).toContainText(path.basename(remote));
    // Only an empty folder has this button: a file that a test adds must come after the list.
    await expect(page.getByRole("button", { name: "Upload", exact: true })).toBeVisible();
});

test.afterEach(() => {
    line.close();
    rmSync(dir, { recursive: true, force: true });
});

async function choose(button: Locator, file: string) {
    const chooser = button.page().waitForEvent("filechooser");
    await button.click();
    await (await chooser).setFiles(file);
}

const upload = (page: Page) => choose(page.getByRole("button", { name: "Upload", exact: true }), src);

const rowOf = (page: Page) => page.getByTestId("transfers-drawer-row").filter({ hasText: target });

// In the row of this upload: the list also has what earlier tests left.
const chooseAgain = (page: Page, file: string) => choose(rowOf(page).getByRole("button", { name: "Choose file" }), file);

const untilSent = (from: number, bytes: number) =>
    expect.poll(() => line.sent() - from, { timeout: 30_000, intervals: [50] }).toBeGreaterThan(bytes);

const sha256 = (file: string) => createHash("sha256").update(readFileSync(file)).digest("hex");

/** The file is there and whole, and nothing is left beside it. */
async function expectArrived(page: Page) {
    await expect(page.getByText("Uploaded big.bin")).toBeVisible({ timeout: 60_000 });
    expect(sha256(target)).toBe(sha256(src));
    expect(readdirSync(path.dirname(target))).toEqual(["big.bin"]);
    // One transfer, whatever happened to it.
    const row = rowOf(page);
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
    await page.waitForTimeout(1_500); // the server is away for so long
    await restartBackend();
    await expectArrived(page);
    expect(line.sent() - before).toBeLessThan(SIZE + PART + 2 * MiB);
});

for (const [where, size] of [["a desktop", { width: 1440, height: 900 }], ["a phone", { width: 390, height: 844 }]] as const) {
    test(`on ${where} an upload goes on after a reload, with the same file only`, async ({ page }) => {
        test.setTimeout(120_000);
        const before = line.sent();
        await upload(page);
        await untilSent(before, 30 * MiB);
        await page.setViewportSize(size);
        const asked = page.waitForEvent("dialog");
        const reloaded = page.reload();
        const dialog = await asked;
        expect(dialog.type()).toBe("beforeunload");
        await dialog.accept();
        await reloaded;

        await page.getByTestId("transfers-button").click();
        await expect(rowOf(page)).toContainText(/Choose the file again to continue · kept until \d/);
        await expect(rowOf(page)).toContainText("waiting");
        if (size.width < 500) {
            for (const name of ["Choose file", "Cancel"]) {
                expect((await rowOf(page).getByRole("button", { name }).boundingBox())!.height).toBeGreaterThanOrEqual(44);
            }
            expect((await page.getByTestId("transfers-drawer").boundingBox())!.width).toBe(size.width);
        }
        const other = path.join(dir, "other.bin");
        writeFileSync(other, randomBytes(SIZE));
        await chooseAgain(page, other);
        await expect(page.getByText(/not the same file/)).toBeVisible();

        const again = line.sent();
        await chooseAgain(page, src);
        await expectArrived(page);
        expect(line.sent() - again).toBeLessThan(SIZE - 2 * PART);
    });
}

test("a paused upload sends nothing until it is continued", async ({ page }) => {
    test.setTimeout(120_000);
    const before = line.sent();
    await upload(page);
    await untilSent(before, 10 * MiB);
    await rowOf(page).getByRole("button", { name: "Pause" }).click();
    await expect(rowOf(page)).toContainText("Paused");
    const paused = line.sent();
    await page.waitForTimeout(2_000); // time to send something, which must not happen
    expect(line.sent() - paused).toBeLessThan(64 * 1024); // the page's own requests
    await rowOf(page).getByRole("button", { name: "Continue" }).click();
    await expectArrived(page);
});

test("a paused upload can be canceled, and leaves nothing", async ({ page }) => {
    const before = line.sent();
    await upload(page);
    await untilSent(before, 10 * MiB);
    await rowOf(page).getByRole("button", { name: "Pause" }).click();
    await expect(rowOf(page)).toContainText("Paused");
    await rowOf(page).getByRole("button", { name: "Cancel" }).click();
    await expect(rowOf(page)).toContainText("canceled");
    await expect.poll(() => readdirSync(path.dirname(target))).toEqual([]);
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
