import type { Page } from "@playwright/test";

import { loginAsAdmin, loginWithForm, openBaselineHost } from "../fixtures/auth";
import { openLine } from "../fixtures/line";
import { expect, test } from "../fixtures/test";

// A shell goes on without the browser, which comes and goes (#695).
const dock = (page: Page) => page.getByTestId("terminal-dock");
const rows = (page: Page) => page.locator(".xterm-rows").filter({ visible: true });
const strip = (page: Page) => dock(page).getByRole("status");
const tabs = (page: Page) => dock(page).getByRole("tablist", { name: "Terminals" }).getByRole("tab");

/** What a full-screen program is made of: the other screen, which it fills and leaves again. */
const PROGRAM = `printf '\\033[?1049h\\033[H'; for i in 1 2 3; do echo "row-$i of it"; done; read -r line; printf '\\033[?1049l'; echo "got-$line"\n`;

test("a terminal goes on while offline, on another device and after a reload", async ({ page, browser }) => {
    const line = await openLine();
    const other = await browser.newContext({ ignoreHTTPSErrors: true });
    try {
        await loginWithForm(page, line.url);
        await openBaselineHost(page);
        await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
        await expect(rows(page)).toContainText(/[$#]/);
        await page.keyboard.type("echo be$((1))fore\n");
        await expect(rows(page)).toContainText("be1fore");
        await page.keyboard.type(PROGRAM);
        await expect(rows(page)).toContainText("row-3 of it");
        await expect(rows(page)).not.toContainText("be1fore");

        const back = line.cut(2_000);
        await expect(strip(page)).toContainText("The shell still runs on the host");
        await back;
        await expect(strip(page)).toBeHidden();
        await expect(rows(page)).toContainText("row-3 of it");

        // The tab is there on another device, which takes the terminal when it opens it.
        const second = await other.newPage();
        await loginAsAdmin(second);
        await openBaselineHost(second);
        await tabs(second).click();
        await expect(rows(second)).toContainText("row-3 of it");
        await expect(strip(page)).toContainText("open on another device");

        await second.reload();
        await expect(rows(second)).toContainText("row-3 of it");

        await strip(page).getByRole("button", { name: "Continue here" }).click();
        await expect(strip(page)).toBeHidden();
        await expect(strip(second)).toContainText("open on another device");
        await page.keyboard.type("hello\n");
        // The program has left its screen, and that of the shell is there again.
        await expect(rows(page)).toContainText("got-hello");
        await expect(rows(page)).toContainText("be1fore");

        await page.keyboard.type("exit\n");
        await expect(tabs(page)).toHaveCount(0);
        await second.reload();
        await expect(second.getByTestId("host-header")).toBeVisible();
        await expect(tabs(second)).toHaveCount(0);
    } finally {
        await other.close();
        line.close();
    }
});
