import { readFileSync } from "node:fs";

import { loginAsAdmin } from "../fixtures/auth";
import { ADMIN_PASSWORD } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// A backup made and downloaded in the browser (#642).
test("backs up the server and downloads the file", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/server");
    await page.getByRole("button", { name: "Back up now" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(/^Password for the backup/).fill("correct horse battery");
    await dialog.getByLabel(/^Repeat the password/).fill("correct horse battery");
    await dialog.getByLabel(/^Password of your account/).fill("not mine");
    await dialog.getByRole("button", { name: "Back up", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("urrent password");
    await dialog.getByLabel(/^Password of your account/).fill(ADMIN_PASSWORD);
    await dialog.getByRole("button", { name: "Back up", exact: true }).click();
    await expect(dialog).toBeHidden();

    // It goes on without the page.
    await page.goto("/admin/settings");
    await page.goto("/admin/server");
    await expect(page.getByText(/The backup is ready/)).toBeVisible();
    await expect(page.getByText("None yet")).toBeVisible();

    await page.getByRole("button", { name: "Download" }).click();
    await dialog.getByLabel(/^Password of your account/).fill(ADMIN_PASSWORD);
    const download = page.waitForEvent("download");
    await dialog.getByRole("button", { name: "Download" }).click();
    const file = await download;
    expect(file.suggestedFilename()).toMatch(/^platypus-.*\.tar\.gz\.age$/);
    expect(readFileSync(await file.path()).subarray(0, 21).toString()).toBe("age-encryption.org/v1");
    await expect(page.getByText("None yet")).toBeHidden();

    await page.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await expect(page.getByRole("button", { name: "Back up now" })).toBeVisible();
});
