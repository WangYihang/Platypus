import { type Locator, type Page, devices } from "@playwright/test";

import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { expect, test } from "../fixtures/test";

// Terminals on a phone: its keyboard has no Ctrl, no Esc and no arrows (#696, #698).
const { viewport, userAgent, hasTouch } = devices["iPhone 13"];
test.use({ viewport, userAgent, hasTouch });

const dock = (page: Page) => page.getByTestId("terminal-dock");
const rows = (page: Page) => page.locator(".xterm-rows").filter({ visible: true });
const tabs = (page: Page) => dock(page).getByRole("tablist", { name: "Terminals" }).getByRole("tab");
const key = (page: Page, name: string) => dock(page).getByRole("toolbar", { name: "Terminal keys" }).getByRole("button", { name, exact: true }).filter({ visible: true });

/** Whether all of it lies within the width of the screen, and nothing covers it. */
const inSight = (what: Locator) =>
    what.evaluate((el) => {
        const { left, right, top, bottom } = el.getBoundingClientRect();
        const at = (x: number) => el.contains(document.elementFromPoint(x, (top + bottom) / 2));
        return left >= 0 && right <= innerWidth && at(left + 3) && at(right - 3);
    });

test("a phone has the missing keys, and shows which terminal is open", async ({ page, browserName }) => {
    test.skip(browserName !== "chromium", "touch is emulated");
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.addStyleTag({ content: ".tsqd-parent-container { display: none }" }); // a button of the development build
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).tap();
    await expect(rows(page)).toContainText(/[$#]/);

    await page.keyboard.type("cat -v\n");
    await key(page, "Esc").tap();
    await key(page, "Shift").tap();
    await key(page, "Tab").tap();
    await key(page, "Alt").tap();
    await page.keyboard.type("b\n");
    await expect(rows(page)).toContainText("^[^[[Z^[b");
    await key(page, "Ctrl").tap();
    await expect(key(page, "Ctrl")).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.type("c");
    await expect(key(page, "Ctrl")).toHaveAttribute("aria-pressed", "false");
    await page.keyboard.type("echo ag$((1))ain\n");
    await expect(rows(page)).toContainText("ag1ain");

    // A keyboard that predicts words: the letter ends no word, and comes at once.
    const cdp = await page.context().newCDPSession(page);
    const compose = (text: string) => cdp.send("Input.imeSetComposition", { text, selectionStart: text.length, selectionEnd: text.length });
    await page.keyboard.type("cat\n");
    await key(page, "Ctrl").tap();
    await compose("c");
    await expect(key(page, "Ctrl")).toHaveAttribute("aria-pressed", "false");
    await compose("echo wo$((1))rd");
    await cdp.send("Input.insertText", { text: "echo wo$((1))rd" });
    await page.keyboard.press("Enter");
    await expect(rows(page)).toContainText("wo1rd");
    await expect(rows(page)).not.toContainText("cecho");

    // The last command again, with an arrow.
    await page.keyboard.type("clear\n");
    await expect(rows(page)).not.toContainText("wo1rd");
    await key(page, "Up").tap();
    await key(page, "Up").tap();
    await page.keyboard.press("Enter");
    await expect(rows(page)).toContainText("wo1rd");

    // Its text can be selected and copied; what was typed meanwhile, and not ended, is not lost.
    await compose("echo ke$((1))pt");
    await dock(page).getByRole("button", { name: "Select text" }).tap();
    const text = dock(page).getByTestId("terminal-text");
    await expect(text).toContainText("wo1rd");
    expect(await text.evaluate((el) => getComputedStyle(el).userSelect)).toBe("text");
    await page.goBack();
    await expect(text).toBeHidden();
    await dock(page).getByRole("button", { name: "Select text" }).tap();
    await dock(page).getByRole("button", { name: "Done", exact: true }).tap();
    await expect(text).toBeHidden();
    await page.keyboard.press("Enter");
    await expect(rows(page)).toContainText("ke1pt");

    await dock(page).getByRole("button", { name: "New terminal", exact: true }).tap();
    await expect(tabs(page)).toHaveCount(2);
    for (const at of [1, 0]) {
        await tabs(page).nth(at).dispatchEvent("click");
        await expect(tabs(page).nth(at)).toHaveAttribute("aria-selected", "true");
        await expect.poll(() => inSight(tabs(page).nth(at).locator("span").first())).toBe(true);
    }
    await expect(dock(page).getByText("This session is recorded").filter({ visible: true })).toBeVisible();
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).overscrollBehaviorY)).toBe("none");
    const x = dock(page).getByRole("button", { name: /^Close / }).first();
    await expect.poll(() => inSight(x)).toBe(true);
    await x.tap();
    await page.getByRole("alertdialog").getByRole("button").last().tap();
    await expect(tabs(page)).toHaveCount(1);
});
