import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";

import { BASELINE_HOST_ID } from "../fixtures/env";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { expect, test } from "../fixtures/test";

// The report on a host (#471), made by the real server about the real
// agent.

async function save(page: Page, button: string): Promise<{ name: string; text: string }> {
    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: button }).click();
    const file = await download;
    return { name: file.suggestedFilename(), text: readFileSync(await file.path(), "utf8") };
}

test("a report is two clicks, and the file needs nothing else", async ({ page, context }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Report", exact: true }).click();
    const dialog = page.getByTestId("host-report-dialog");
    await expect(dialog.getByRole("listitem")).toHaveCount(12);
    await expect(dialog.getByRole("checkbox", { name: "Include commands" })).not.toBeChecked();
    const { name, text } = await save(page, "Download HTML");
    expect(name).toMatch(/^report-.+\.html$/);
    await expect(dialog).toBeHidden();

    // It opens on its own, asks for nothing and runs nothing.
    const report = await context.newPage();
    const complaints: string[] = [];
    report.on("console", (m) => complaints.push(m.text()));
    report.on("request", (r) => complaints.push(r.url()));
    await report.setContent(text);
    await expect(report.getByRole("heading", { name: "Contents" })).toBeVisible();
    await expect(report.getByRole("row", { name: /^Alerts/ })).toContainText("Included");
    await expect(report.getByText("Commands were left out.")).toBeVisible();
    await expect(report.locator("body")).toHaveCSS("background-color", "rgb(255, 255, 255)");
    expect(complaints).toEqual([]);
});

test("sections can be left out, commands put in, and the data had as JSON", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Report", exact: true }).click();
    await page.getByRole("checkbox", { name: "Packages" }).click();
    await page.getByRole("checkbox", { name: "Include commands" }).click();
    const { name, text } = await save(page, "Download JSON");
    expect(name).toMatch(/^report-.+\.json$/);
    const report = JSON.parse(text);
    expect(report.host.id).toBe(BASELINE_HOST_ID);
    expect(report.commands).toBe(true);
    const state = Object.fromEntries(report.sections.map((s: { section: string; state: string }) => [s.section, s.state]));
    expect(state.packages).toBe("left_out");
    expect(state.alerts).toBe("included");
});
