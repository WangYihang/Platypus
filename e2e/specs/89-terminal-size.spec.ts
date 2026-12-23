import { expect, test } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID } from "../fixtures/env";

// The shell has to know the size of its pane, also when that is small:
// full-screen programs draw by it.
test("a shell in a low window has the rows and columns its pane shows", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 520 });
    await loginAsAdmin(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/info`);
    await page.getByTestId("host-header").getByRole("button", { name: "Open terminal", exact: true }).click();
    const shown = page.locator(".xterm-rows");
    await expect(shown).toContainText(/[#$]/);

    /** The shell's rows and columns, and the rows of its pane. */
    const sizes = async (mark: string) => {
        await page.keyboard.type(`clear; echo ${mark}=$(stty size)x\n`);
        const answer = new RegExp(`${mark}=(\\d+) (\\d+)x`);
        await expect(shown).toContainText(answer);
        const [, rows, cols] = answer.exec((await shown.textContent())!)!;
        return { rows: Number(rows), cols: Number(cols), pane: await shown.locator("> div").count() };
    };
    /** The shell learns of a new size a moment after the pane has it. */
    const resized = async (mark: string, columns: number) => {
        let tries = 0;
        await expect(async () => {
            const now = await sizes(`${mark}${tries++}`);
            expect(now.rows).toBe(now.pane);
            expect(now.cols).toBeLessThan(columns);
        }).toPass({ timeout: 15_000 });
    };
    const low = await sizes("low");
    expect(low.pane).toBeLessThan(10);
    expect(low.rows).toBe(low.pane);

    await page.setViewportSize({ width: 800, height: 520 });
    await resized("n", low.cols);

    await page.setViewportSize({ width: 320, height: 520 });
    await resized("p", 40);
});
