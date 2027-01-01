import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { Page } from "@playwright/test";

import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { BASELINE_HOST_ID } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Typed text is not lost without a question (#697). The baseline agent runs on this
// machine, so its disk is ours.

let dir: string;

test.beforeEach(async ({ page }) => {
    dir = mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-unsaved-"));
    for (const name of ["a.txt", "b.txt"]) writeFileSync(path.join(dir, name), `text of ${name}\n`);
    await loginAsAdmin(page);
});
test.afterEach(() => rmSync(dir, { recursive: true, force: true }));

const question = (page: Page) => page.getByRole("alertdialog", { name: "Discard unsaved text?" });

async function keep(page: Page) {
    await question(page).getByRole("button", { name: "Keep editing" }).click();
    await expect(question(page)).toBeHidden();
}

test("a file with changes asks before another file, the x, a menu item and Back", async ({ page }) => {
    await openBaselineHost(page);
    // By a click, so that Back stays in the UI.
    await page.getByRole("link", { name: "Hosts", exact: true }).click();
    // Not the first one: tests before this may have left hosts that are offline.
    await page.getByTestId("hosts-table").locator(`a[href*="${BASELINE_HOST_ID}"]`).first().click();
    await page.getByTestId("host-view-files").click();
    await page.getByRole("button", { name: "Edit path" }).click();
    await page.getByLabel("Go to path").fill(dir);
    await page.getByLabel("Go to path").press("Enter");
    const row = (name: string) => page.locator(`[data-entry-name="${name}"]`);
    const pane = page.getByTestId("preview-pane");
    const text = pane.locator(".cm-content");
    await row("a.txt").click();
    await expect(text).toHaveText("text of a.txt");
    await text.fill("changed");

    const ways = [
        () => row("b.txt").click(),
        () => pane.getByRole("button", { name: "Close preview" }).click(),
        () => page.getByRole("link", { name: "Hosts", exact: true }).click(),
        () => page.evaluate(() => history.go(-2)),
    ];
    for (const leave of ways) {
        await leave();
        await expect(question(page)).toContainText("a.txt");
        await keep(page);
        await expect(text).toHaveText("changed");
    }

    await pane.getByRole("button", { name: "Save" }).click();
    await expect.poll(() => readFileSync(path.join(dir, "a.txt"), "utf8")).toBe("changed");
    await row("b.txt").click();
    await expect(text).toHaveText("text of b.txt");

    await text.fill("not wanted");
    await row("a.txt").click();
    await question(page).getByRole("button", { name: "Discard" }).click();
    await expect(text).toHaveText("changed");
    expect(readFileSync(path.join(dir, "b.txt"), "utf8")).toBe("text of b.txt\n");
});

test("a dialog with typed text stays on a click outside, and its x asks", async ({ page }) => {
    const open = () => page.getByRole("button", { name: "New project" }).click();
    const dialog = page.getByRole("dialog");
    await open();
    await expect(dialog).toBeVisible();
    // It listens for clicks outside a moment after it is shown.
    await expect(async () => {
        await page.mouse.click(5, 5);
        await expect(dialog).toBeHidden({ timeout: 1_000 });
    }).toPass();

    await open();
    const field = dialog.getByRole("textbox").first();
    await field.fill("typed");
    await page.mouse.click(5, 5);
    await expect(field).toHaveValue("typed");
    await expect(question(page)).toBeHidden();
    await dialog.getByRole("button", { name: "Close" }).click();
    await keep(page);
    await expect(field).toHaveValue("typed");
    await dialog.getByRole("button", { name: "Close" }).click();
    await question(page).getByRole("button", { name: "Discard" }).click();
    await expect(dialog).toBeHidden();
});
