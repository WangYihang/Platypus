import { mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import type { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";

// The terminal dock (#529) with the real agent: it opens on its key, starts
// nothing by itself, and keeps shells running until they are closed.
const dock = (page: Page) => page.getByTestId("terminal-dock");
const rows = (page: Page) => page.locator(".xterm-rows").first();
const openButton = (page: Page) =>
    page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true });

// Every shell the server starts leaves a recording.
async function shellsStarted(): Promise<number> {
    const r = await fetch(`${backendURL}/api/v1/projects/default/recordings?limit=1`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    return ((await r.json()) as { total: number }).total;
}

test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await expect(openButton(page)).toBeEnabled({ timeout: 15_000 });
});

test("Ctrl+` opens and closes it anywhere, and starts no shell", async ({ page }) => {
    const before = await shellsStarted();
    await expect(dock(page)).toHaveAttribute("data-open", "false");
    await page.keyboard.press("Control+Backquote");
    await expect(dock(page).getByText("No open terminals")).toBeVisible();
    await page.keyboard.press("Control+Backquote");
    await expect(dock(page)).toHaveAttribute("data-open", "false");

    // Also where there is no host, and from a field.
    await page.goto("/projects/default/hosts");
    await expect(dock(page)).toHaveCount(0);
    await page.getByPlaceholder("Search name, OS or IP", { exact: true }).focus();
    await page.keyboard.press("Control+Backquote");
    await expect(dock(page).getByText("Pick a host to open a shell on it.")).toBeVisible();
    await page.keyboard.press("Control+Backquote");
    await expect(dock(page)).toHaveCount(0);
    await expect(page.getByPlaceholder("Search name, OS or IP", { exact: true })).toBeFocused();
    expect(await shellsStarted()).toBe(before);
});

test("what is typed before the connection is there arrives", async ({ page }) => {
    let connect = () => {};
    const typed = new Promise<void>((resolve) => (connect = resolve));
    // The page's socket opens when this is through.
    await page.routeWebSocket(/\/terminal\/ws/, async (ws) => {
        await typed;
        ws.connectToServer();
    });
    await openButton(page).click();
    // The terminal takes the keyboard by itself.
    await expect(page.locator(".xterm-helper-textarea")).toBeFocused();
    await page.keyboard.type("echo early-$((40+2))\n");
    connect();
    await expect(rows(page)).toContainText("early-42");
});

test("a shell outlives navigation and collapsing, and closing it asks", async ({ page }) => {
    const before = await shellsStarted();
    await openButton(page).click();
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });
    // The terminal has the keyboard as it opens.
    await page.keyboard.type("echo alive-$((40+2))\n");
    await expect(rows(page)).toContainText("alive-42", { timeout: 10_000 });

    // Its own key works from inside; the shell's keys stay the shell's.
    await page.keyboard.type("half a line");
    await page.keyboard.press("Control+k");
    await page.keyboard.press("Control+c");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(rows(page)).toContainText("^C");
    await page.keyboard.press("Control+Backquote");
    await expect(dock(page)).toHaveAttribute("data-open", "false");
    await expect(page.locator(".xterm")).toHaveCount(1);

    // Away to another project page, and out of the project.
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Activity" }).click();
    await page.getByRole("link", { name: "Platypus, all projects" }).click();
    await expect(page).toHaveURL("/projects");
    await page.keyboard.press("Control+Backquote");
    await expect(rows(page)).toContainText("alive-42");
    await page.keyboard.type("echo still-$((1+1))\n");
    await expect(rows(page)).toContainText("still-2");
    expect(await shellsStarted()).toBe(before + 1);

    await page.getByRole("button", { name: /^Close terminal/ }).click();
    const ask = page.getByRole("alertdialog");
    await expect(ask).toContainText("Its shell ends");
    await ask.getByRole("button", { name: "Cancel" }).click();
    // Its button has the name of the tab's while it fades out.
    await expect(ask).toHaveCount(0);
    await expect(page.locator(".xterm")).toHaveCount(1);
    await page.getByRole("button", { name: /^Close terminal/ }).click();
    await ask.getByRole("button", { name: "Close terminal" }).click();
    await expect(page.locator(".xterm")).toHaveCount(0);
    await expect(dock(page)).toHaveCount(0);
});

test("tabs, height and maximize", async ({ page }) => {
    await openButton(page).click();
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });
    await page.getByRole("button", { name: "New terminal", exact: true }).click();
    const tabs = dock(page).getByRole("tablist", { name: "Terminals" }).getByRole("tab");
    await expect(tabs).toHaveCount(2);
    await expect(tabs.nth(1)).toHaveAttribute("aria-selected", "true");
    await tabs.nth(1).focus();
    await page.keyboard.press("ArrowLeft");
    await expect(tabs.nth(0)).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(tabs.nth(0)).toHaveAttribute("aria-selected", "true");

    const height = async () => (await dock(page).boundingBox())!.height;
    const before = await height();
    const seam = (await page.getByRole("separator", { name: "Terminal height" }).boundingBox())!;
    await page.mouse.move(seam.x + 300, seam.y + seam.height / 2);
    await page.mouse.down();
    await page.mouse.move(seam.x + 300, seam.y - 96, { steps: 5 });
    await page.mouse.up();
    const after = await height();
    expect(after).toBeGreaterThan(before + 80);

    await page.getByRole("button", { name: "Maximize the panel" }).click();
    await expect(page.getByRole("main")).toBeHidden();
    await page.getByRole("button", { name: "Restore panel height" }).click();
    await expect(page.getByRole("main")).toBeVisible();
    expect(Math.abs((await height()) - after)).toBeLessThanOrEqual(1);

    // A reload ends the shells and opens none; the height is remembered.
    const started = await shellsStarted();
    await page.reload();
    await expect(openButton(page)).toBeEnabled({ timeout: 15_000 });
    await expect(dock(page)).toHaveAttribute("data-open", "false");
    await page.waitForTimeout(1_000); // time for a shell to open, which must not happen
    await expect(page.locator(".xterm")).toHaveCount(0);
    expect(await shellsStarted()).toBe(started);
    await page.keyboard.press("Control+Backquote");
    expect(Math.abs((await height()) - after)).toBeLessThanOrEqual(1);
});

test("a terminal opened from a menu has the keyboard, and Escape gives it back", async ({ page }) => {
    const terminals = dock(page).getByRole("tablist", { name: "Terminals" }).getByRole("tab");
    const typing = page.locator(".xterm-helper-textarea:visible");
    const arrow = page.getByRole("button", { name: "Open terminal with a shell" });
    await arrow.click();
    await page.keyboard.press("Escape");
    await expect(arrow).toBeFocused();
    await arrow.click();
    await page.getByRole("menuitemradio").first().click();
    await expect(terminals).toHaveCount(1);
    await expect(typing).toBeFocused();

    await dock(page).getByRole("button", { name: "Choose a shell or host" }).click();
    await page.getByRole("menuitemradio").first().click();
    await expect(terminals).toHaveCount(2);
    await expect(typing).toBeFocused();

    await page.getByTestId("host-view-files").click();
    const folder = page.getByRole("row").filter({ has: page.getByText("etc", { exact: true }) });
    await folder.click({ button: "right" });
    await page.keyboard.press("Escape");
    await expect(folder).toBeFocused();
    await folder.click({ button: "right" });
    await page.getByRole("menuitem", { name: "Open in terminal here" }).click();
    await expect(terminals).toHaveCount(3);
    await expect(typing).toBeFocused();
});

test("the file browser opens a shell in a folder, but types no name with control characters", async ({ page }) => {
    const dir = realpathSync(mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-dir-")));
    try {
        writeFileSync(path.join(dir, "file.txt"), "");
        mkdirSync(path.join(dir, "it's $(here)"));
        // Ctrl-U empties the line of the shell.
        mkdirSync(path.join(dir, "odd\x15echo ran-$((40+2)) #"));
        await page.goto(`${page.url().replace(/\/hosts\/([^/?]+).*/, "/hosts/$1")}/files?file=${path.join(dir, "file.txt")}`);
        // ?file= leaves only that file in the list.
        await page.getByLabel("Filter files").fill("");
        let shells = 0;
        const openIn = async (name: RegExp) => {
            await page.locator("[data-entry-name]").filter({ hasText: name }).click({ button: "right" });
            await page.getByRole("menuitem", { name: "Open in terminal here" }).click();
            await expect(page.getByTestId("terminal-started-shell")).toHaveCount(++shells, { timeout: 15_000 });
            await expect(page.locator(".xterm-helper-textarea:visible")).toBeFocused();
        };
        await openIn(/here/);
        await page.keyboard.type("pwd | tr a-z A-Z\n");
        await expect(rows(page)).toContainText("IT'S $(HERE)", { timeout: 10_000 });
        await openIn(/odd/);
        await expect(page.getByText("characters that cannot be typed into")).toBeVisible();
        await page.keyboard.type("echo usable-$((40+2))\n");
        await expect(page.locator(".xterm-rows").last()).toContainText("usable-42", { timeout: 10_000 });
        await expect(page.locator(".xterm-rows").last()).not.toContainText("ran-");
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
});
