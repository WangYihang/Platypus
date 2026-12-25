import { mkdirSync, mkdtempSync, readFileSync, realpathSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { loginAsAdmin } from "../fixtures/auth";
import { dragOver } from "../fixtures/drag";
import { BASELINE_HOST_ID } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Files dropped on a terminal (#674), with the real agent on this machine.
test("files dropped on a terminal go to its folder, or the page asks for one", async ({ page }) => {
    const dir = realpathSync(mkdtempSync(join(tmpdir(), "platypus-drop-")));
    const mine = join(dir, "mine");
    const there = join(dir, "there");
    mkdirSync(join(mine, "photos", "trip"), { recursive: true });
    mkdirSync(join(mine, "photos", "empty"));
    mkdirSync(there);
    writeFileSync(join(mine, "a.txt"), "new");
    writeFileSync(join(mine, "photos", "trip", ".cat"), "cat");
    writeFileSync(join(there, "a.txt"), "old");

    await loginAsAdmin(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/info`);
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
    const screen = page.locator(".xterm-screen");
    const shown = page.locator(".xterm-rows");
    await expect(shown).toContainText(/[#$]/);
    await page.keyboard.type(`cd ${there} && echo mo"ved"\n`);
    await expect(shown).toContainText("moved");

    const files = [join(mine, "a.txt"), join(mine, "photos")];
    const drag = await dragOver(screen, files);
    await expect(page.getByText(`Drop to upload to ${there}`)).toBeVisible();
    await drag.drop();
    const panel = page.getByRole("dialog", { name: "Upload files" });
    await expect(panel).toContainText("a.txt already exists");
    await panel.getByRole("button", { name: "Replace" }).click();
    await expect(panel).toContainText(`Uploaded to ${there}`);
    await expect(panel).toContainText("1 empty folder was left out");
    expect(readFileSync(join(there, "a.txt"), "utf8")).toBe("new");
    expect(readFileSync(join(there, "photos", "trip", ".cat"), "utf8")).toBe("cat");
    await panel.getByRole("button", { name: "Close" }).click();

    // The keyboard is back in the terminal. What runs there now is no shell.
    await page.keyboard.type("echo wa\"iting\"; sleep 300\n");
    await expect(shown).toContainText("waiting");
    await (await dragOver(screen, [files[0]!])).drop();
    await expect(panel).toContainText("sleep is running in the terminal");
    const folder = panel.getByRole("textbox");
    await expect(folder).toHaveValue(there);
    await folder.fill(join(there, "new"));
    await panel.getByRole("button", { name: "Upload 1 file" }).click();
    await expect(panel).toContainText(`There is no folder ${join(there, "new")}`);
    await panel.getByRole("button", { name: "Create folder and upload" }).click();
    await expect(panel).toContainText("Uploaded to");
    expect(readFileSync(join(there, "new", "a.txt"), "utf8")).toBe("new");

    // Files takes folders too, and shows them.
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/files?file=${join(there, "new", "a.txt")}`);
    await page.getByRole("button", { name: "Clear filter" }).or(page.getByRole("button", { name: "Clear" })).first().click();
    const list = page.locator("table");
    await expect(list).toContainText("a.txt");
    await (await dragOver(list, [files[1]!])).drop();
    await expect(page.getByRole("dialog", { name: "Upload files" })).toContainText("Uploaded to");
    await expect(list).toContainText("photos");
    expect(readFileSync(join(there, "new", "photos", "trip", ".cat"), "utf8")).toBe("cat");
});
