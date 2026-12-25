import { createHash, randomBytes } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";

// A file arrives on the host as it was sent, whichever way it goes: more
// than 256 KiB once kept only the last piece, more than 11 MiB was cut
// (#567). The baseline agent runs on this machine, so its disk is ours.
const KiB = 1024;
const SIZES: Array<[string, number]> = [
    ["300 KiB", 300 * KiB],
    ["20 MiB", 20 * 1024 * KiB],
];

let local: string;
let remote: string;

test.beforeEach(async ({ page }) => {
    local = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-upload-src-"));
    remote = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-upload-dst-"));
    await loginAsAdmin(page);
    await openBaselineHost(page);
});

test.afterEach(() => {
    for (const dir of [local, remote]) rmSync(dir, { recursive: true, force: true });
});

async function openDir(page: Page) {
    await page.getByRole("button", { name: "Edit path" }).click();
    await page.getByLabel("Go to path").fill(remote);
    await page.getByLabel("Go to path").press("Enter");
    await expect(page.getByTestId("files-breadcrumb-row")).toContainText(path.basename(remote));
}

const sha256 = (file: string) => createHash("sha256").update(readFileSync(file)).digest("hex");

function localFile(name: string, size: number): string {
    const file = path.join(local, name);
    writeFileSync(file, randomBytes(size));
    return file;
}

for (const [label, size] of SIZES) {
    test(`the upload button sends ${label} whole`, async ({ page }) => {
        await openDir(page);
        const src = localFile("button.bin", size);
        const chooser = page.waitForEvent("filechooser");
        await page.getByRole("button", { name: "Upload", exact: true }).click();
        await (await chooser).setFiles(src);
        await expect(page.getByText("Uploaded button.bin")).toBeVisible({ timeout: 45_000 });
        expect(sha256(path.join(remote, "button.bin"))).toBe(sha256(src));
    });

    test(`drag and drop sends ${label} whole`, async ({ page }) => {
        await openDir(page);
        const src = localFile("drop.bin", size);
        // The browser reads the file from an input: it is too large to
        // pass into the page.
        await page.evaluate(() => {
            const input = document.createElement("input");
            input.type = "file";
            input.id = "e2e-drop-source";
            document.body.append(input);
        });
        await page.locator("#e2e-drop-source").setInputFiles(src);
        const dataTransfer = await page.evaluateHandle(() => {
            const dt = new DataTransfer();
            dt.items.add((document.getElementById("e2e-drop-source") as HTMLInputElement).files![0]);
            return dt;
        });
        // The event bubbles from the empty directory's button to the listing.
        await page.getByRole("button", { name: "Upload", exact: true }).dispatchEvent("drop", { dataTransfer });
        await expect(page.getByRole("dialog", { name: "Upload files" })).toContainText("Uploaded to", { timeout: 45_000 });
        expect(sha256(path.join(remote, "drop.bin"))).toBe(sha256(src));
    });
}

test("the editor saves 300 KiB whole", async ({ page }) => {
    const text = randomBytes(150 * KiB).toString("hex").replace(/.{99}/g, "$&\n");
    const file = path.join(remote, "edit.txt");
    writeFileSync(file, text);
    await openDir(page);
    await page.getByText("edit.txt", { exact: true }).first().dblclick();
    const editor = page.locator(".cm-content");
    await editor.click();
    await page.keyboard.press("ControlOrMeta+Home");
    await page.keyboard.type("edited ");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText(`Saved ${file}`)).toBeVisible({ timeout: 20_000 });
    expect(readFileSync(file, "utf8") === `edited ${text}`).toBe(true);
});
