import { mkdirSync, mkdtempSync, readdirSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import type { Locator, Page } from "@playwright/test";

import { fakeAlerts } from "../fixtures/alerts";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { ADMIN_PASSWORD, ADMIN_USERNAME, BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Work without the mouse (#664). Nothing here clicks or gives an element the
// focus: whatever has it got it by a key.
const keys = (page: Page) => page.keyboard;
const files = (page: Page) => page.getByTestId("files-chrome");
const row = (page: Page, name: string) => page.locator(`tr[data-row="${name}"]`);
const overview = (page: Page) => page.getByRole("dialog", { name: "Keyboard shortcuts" });

/** Goes on with Tab as far as a control, and wants to see the focus at each stop. */
async function tabTo(page: Page, to: Locator, back = false) {
    await to.waitFor({ timeout: 15_000 });
    for (let i = 0; i < 60; i++) {
        if (await to.evaluate((e) => e === document.activeElement)) return;
        await keys(page).press(back ? "Shift+Tab" : "Tab");
        const unseen = await page.evaluate(() => {
            const e = document.activeElement!;
            const { outlineStyle, outlineWidth, boxShadow } = getComputedStyle(e);
            const seen = (outlineStyle !== "none" && outlineWidth !== "0px") || boxShadow !== "none" || e.matches("body, #main, .xterm-helper-textarea, .tsqd-open-btn");
            return seen ? "" : e.outerHTML.slice(0, 200);
        });
        expect(unseen, "the focus cannot be seen").toBe("");
    }
    await expect(to).toBeFocused();
}

async function openPalette(page: Page) {
    await keys(page).press("Control+k");
    await expect(page.getByPlaceholder(/^Go to a page/)).toBeFocused();
}

/** Closing the palette leads back to where the focus was. */
async function paletteLeadsBack(page: Page, to: Locator) {
    for (const close of ["Escape", "Control+k"]) {
        await openPalette(page);
        await keys(page).press(close);
        await expect(to).toBeFocused();
    }
}

async function goTo(page: Page, what: string) {
    await openPalette(page);
    await keys(page).type(what);
    await expect(page.getByRole("option", { selected: true })).toContainText(what);
    await keys(page).press("Enter");
    await expect(page.getByRole("dialog")).toHaveCount(0);
}

let dir: string;
test.beforeEach(() => {
    dir = realpathSync(mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-keyboard-")));
});
test.afterEach(() => rmSync(dir, { recursive: true, force: true }));

test("a day's work with the keyboard alone", async ({ page }) => {
    test.setTimeout(120_000);
    const src = path.join(dir, "report.txt");
    const remote = path.join(dir, "remote");
    mkdirSync(path.join(remote, "empty"), { recursive: true });
    writeFileSync(src, "what it reports");
    writeFileSync(path.join(remote, "a.txt"), "a");
    await fakeAlerts(page);
    // From the start: a key is faster than a listener.
    page.on("filechooser", (chooser) => void chooser.setFiles(src));

    // Sign in.
    await page.goto("/login");
    for (const [label, value] of [["Server URL", backendURL], ["Username", ADMIN_USERNAME], ["Password", ADMIN_PASSWORD]] as const) {
        await tabTo(page, page.getByLabel(label, { exact: true }));
        await keys(page).press("Control+a");
        await keys(page).type(value);
    }
    await keys(page).press("Enter");
    await expect(page).toHaveURL(/\/projects/);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    // Find a host.
    await tabTo(page, page.getByRole("button", { name: /^default Default/ }));
    await keys(page).press("Enter");
    await expect(page).toHaveURL(/\/projects\/default\//);
    await goTo(page, "Hosts");
    await expect(page.getByTestId("hosts-table").locator("[data-row]").first()).toBeVisible();
    await keys(page).press("/");
    await expect(page.getByPlaceholder("Search name, OS or IP", { exact: true })).toBeFocused();
    await keys(page).type(os.hostname());
    await expect(page).toHaveURL(/q=/);
    await keys(page).press("ArrowDown");
    await expect(page.locator("[data-row]:focus")).toContainText(os.hostname());
    // Other specs may have left agents of the same name, and offline.
    const host = page.locator(`[data-row="${BASELINE_HOST_ID}"]`);
    await expect(host).toBeVisible();
    for (let i = 0; i < 20 && !(await host.evaluate((e) => e === document.activeElement)); i++) await keys(page).press("ArrowDown");
    await expect(host).toBeFocused();
    await keys(page).press("Enter");
    await expect(page).toHaveURL(/\/hosts\/[\w-]+/);

    // A terminal, and back out of it.
    const shell = page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true });
    await expect(shell).toBeEnabled();
    await tabTo(page, shell);
    await keys(page).press("Enter");
    await expect(page.locator(".xterm-helper-textarea")).toBeFocused();
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible();
    await keys(page).type("echo key-$((40+2))?/\n");
    await expect(page.locator(".xterm-rows").first()).toContainText("key-42?/");
    await expect(overview(page)).toHaveCount(0);
    await keys(page).press("Control+Backquote");
    await expect(shell).toBeFocused();
    await paletteLeadsBack(page, shell);

    // Upload a file and rename it.
    await tabTo(page, page.getByRole("tab", { name: "Files" }).or(page.getByRole("link", { name: "Files", exact: true })).first());
    await keys(page).press("Enter");
    await expect(files(page)).toBeVisible();
    await keys(page).press("Control+l");
    await expect(page.getByTestId("files-path-input")).toBeFocused();
    await keys(page).press("Control+a");
    await keys(page).type(remote);
    await keys(page).press("Enter");
    await expect(row(page, "a.txt")).toBeVisible();
    await tabTo(page, page.getByTestId("files-add"));
    await keys(page).press("Enter");
    await expect(page.getByRole("menuitem", { name: "Upload" })).toBeFocused();
    await keys(page).press("Enter");
    await expect(row(page, "report.txt")).toBeVisible();
    await keys(page).press("Escape"); // the list of transfers, which lies over the files
    await expect(page.getByTestId("transfers-drawer")).toHaveCount(0);
    await keys(page).press("Control+f");
    await keys(page).press("ArrowDown");
    await expect(row(page, "empty")).toBeFocused();
    await keys(page).press("End");
    await expect(row(page, "report.txt")).toBeFocused();
    await keys(page).press("F2");
    await expect(page.getByRole("dialog").getByRole("textbox")).toBeFocused();
    // F2 selects the file: the preview has to read it before its name changes.
    await expect(page.getByTestId("preview-pane")).toContainText("what it reports");
    await keys(page).press("Control+a");
    await keys(page).type("done.txt");
    await keys(page).press("Enter");
    await expect(row(page, "done.txt")).toBeFocused();
    expect(readdirSync(remote).sort()).toEqual(["a.txt", "done.txt", "empty"]);

    // Acknowledge an alert.
    await goTo(page, "Alerts");
    const alerts = page.getByTestId("alerts-table").locator("tbody tr");
    await expect(alerts).toHaveCount(3);
    await tabTo(page, alerts.first().getByRole("button", { name: "Acknowledge" }));
    await keys(page).press("Enter");
    await expect(alerts).toHaveCount(2);
    await expect(alerts.first().getByRole("button", { name: "Acknowledge" })).toBeFocused();

    // Change a setting.
    await goTo(page, "Preferences");
    const density = page.getByRole("combobox", { name: "Density" });
    await tabTo(page, density);
    await keys(page).press("Enter");
    await keys(page).press("ArrowDown");
    await keys(page).press("Enter");
    await expect(density).toBeFocused();
    await expect(density).toContainText("Compact");
});

test("the folders of a host: in, out, and a new one", async ({ page }) => {
    mkdirSync(path.join(dir, "b", "inner"), { recursive: true });
    mkdirSync(path.join(dir, "empty"));
    writeFileSync(path.join(dir, "z.txt"), "z");
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await expect(page.locator("tr[data-row]").first()).toBeVisible();
    await keys(page).press("Control+l");
    await keys(page).press("Control+a");
    await keys(page).type(dir);
    await keys(page).press("Enter");
    await expect(row(page, "b")).toBeVisible();
    await keys(page).press("Control+f");
    await keys(page).press("ArrowDown");
    await expect(row(page, "b")).toBeFocused();
    await keys(page).press("Enter");
    await expect(row(page, "inner")).toBeFocused();
    await keys(page).press("Backspace");
    await expect(row(page, "b")).toBeFocused();
    await keys(page).press("ArrowDown");
    await keys(page).press("Enter");
    await expect(page.getByText("Empty directory")).toBeVisible();
    await keys(page).press("Backspace");
    await expect(row(page, "empty")).toBeFocused();

    await keys(page).press("Alt+n");
    await keys(page).type("new");
    await keys(page).press("Enter");
    await expect(row(page, "new")).toBeVisible();
    await expect(row(page, "empty")).toBeFocused();

    // Space selects, Delete asks about the selection, Escape gives the row back.
    await keys(page).press("Space");
    await expect(row(page, "empty")).toHaveAttribute("data-selected", "true");
    await keys(page).press("Delete");
    await expect(page.getByRole("alertdialog").or(page.getByRole("dialog"))).toBeVisible();
    await keys(page).press("Escape");
    await expect(row(page, "empty")).toBeFocused();

    // The preview opens beside the list, and its key closes it from inside.
    await keys(page).press("End");
    await keys(page).press("Enter");
    const close = page.getByRole("button", { name: "Close preview" });
    await expect(close).toBeVisible();
    await tabTo(page, close);
    await keys(page).press("Escape");
    await expect(close).toHaveCount(0);
    await expect(row(page, "z.txt")).toBeFocused();
});

test("a long list, of which only the rows in view are drawn", async ({ page }) => {
    await fakeFleet(page, { more: 597 });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    const table = page.getByTestId("hosts-table");
    const at = () => page.evaluate(() => Number(document.activeElement!.closest("tr")?.getAttribute("aria-rowindex")));
    await expect(table.locator("[data-row]").first()).toBeVisible();
    for (let n = 100; n < 600; n += 100) {
        const more = page.waitForResponse((r) => r.url().includes(`cursor=${n}`));
        await page.getByRole("button", { name: /^Load more/ }).press("Enter");
        await more;
        await expect(page.locator("[data-testid=load-more][aria-busy=true]")).toHaveCount(0);
    }
    await keys(page).press("/");
    await expect(table.locator("tr[aria-rowindex='2']")).toBeInViewport();
    // The list goes on at the first row of those that came last.
    await keys(page).press("ArrowDown");
    await expect.poll(at).toBe(502);
    await keys(page).press("Home");
    await expect.poll(at).toBe(2);
    await keys(page).press("End");
    await expect.poll(at).toBe(601);
    await expect(page.locator("[data-row]:focus")).toBeInViewport({ ratio: 1 });
    await keys(page).press("Home");
    for (let i = 0; i < 60; i++) await keys(page).press("ArrowDown");
    await expect.poll(at).toBe(62);
    await expect(page.locator("[data-row]:focus")).toBeInViewport({ ratio: 1 });
    // The controls of the row come next, and the arrows go on from them.
    await keys(page).press("Tab");
    await expect(page.locator("[data-row] :focus")).toHaveCount(1);
    expect(await at()).toBe(62);
    await keys(page).press("ArrowUp");
    await expect.poll(at).toBe(61);
    await keys(page).press("Space");
    await expect(page.getByTestId("selection-bar")).toContainText("1 selected");
    await expect(page.locator("[data-row]:focus")).toHaveCount(1);
    await keys(page).press("Enter");
    await expect(page).toHaveURL(/\/hosts\/[\w-]+\//);
});

test("the overview has the shortcuts of the page, and no key acts while one types", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    await expect(page.locator("[data-row]").first()).toBeVisible();
    await keys(page).press("?");
    await expect(overview(page)).toContainText("Previous or next row");
    await expect(overview(page)).toContainText("Go to the search field of the page");
    await expect(overview(page)).not.toContainText("Go to the parent folder");
    // Neither "/" nor "?" in a dialog.
    await keys(page).press("/");
    await expect(overview(page)).toBeVisible();
    await keys(page).press("Escape");
    await expect(overview(page)).toHaveCount(0);

    await keys(page).press("/");
    await keys(page).type("a/b?");
    await expect(page.getByPlaceholder("Search name, OS or IP", { exact: true })).toHaveValue("a/b?");
    await expect(overview(page)).toHaveCount(0);

    await page.goto("/preferences");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await keys(page).press("?");
    await expect(overview(page)).toBeVisible();
    await expect(overview(page)).not.toContainText("Previous or next row");
    await expect(overview(page)).not.toContainText("Go to the search field of the page");
});

test("the palette finds sections of the guides, below the pages", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    await expect(page.locator("[data-row]").first()).toBeVisible();
    await openPalette(page);
    await keys(page).type("alerts");
    const guides = page.getByRole("group", { name: "Guides" });
    await expect(guides.getByRole("option").first()).toBeVisible();
    await expect(page.getByRole("option", { selected: true })).toHaveText(/^Alerts/);
    expect(await guides.getByRole("option").count()).toBeLessThanOrEqual(6);
    await keys(page).press("Control+a");
    await keys(page).type("quiet hours");
    await expect(page.getByRole("option", { selected: true })).toContainText(/quiet|mute/i);
    await keys(page).press("Enter");
    await expect(page).toHaveURL(/\/help\//);
});
