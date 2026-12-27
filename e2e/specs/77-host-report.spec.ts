import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";

import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { loginAsAdmin, loginAsMember, openBaselineHost } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Reports on a host (#471), made by the real server about the real agent.

const viewer = (page: Page) => page.getByTestId("host-report-viewer");
const report = (page: Page) => page.frameLocator('iframe[title="Report"]');

async function save(page: Page, button: string): Promise<{ name: string; text: string }> {
    const download = page.waitForEvent("download");
    await viewer(page).getByRole("button", { name: button }).click();
    const file = await download;
    return { name: file.suggestedFilename(), text: readFileSync(await file.path(), "utf8") };
}

test("a report is two clicks, is kept, and its file needs nothing else", async ({ page, context }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Report", exact: true }).click();
    const dialog = page.getByTestId("host-report-dialog");
    await expect(dialog.getByRole("listitem")).toHaveCount(13);
    await expect(dialog.getByRole("checkbox", { name: "Include commands" })).not.toBeChecked();
    await expect(dialog.getByRole("checkbox", { name: "Include environment values" })).not.toBeChecked();
    await dialog.getByRole("button", { name: "Create report" }).click();

    await expect(report(page).getByRole("heading", { name: "Contents" })).toBeVisible();
    await expect(report(page).getByRole("row", { name: /^Alerts/ })).toContainText("Included");
    // A PDF comes first.
    await expect(viewer(page).getByRole("button", { name: /^Download/ })).toHaveText(["Download PDF", "Download HTML", "Download JSON"]);
    const pdf = await save(page, "Download PDF");
    expect(pdf.name).toMatch(/^report-.+\.pdf$/);
    expect(pdf.text).toMatch(/^%PDF-/);
    const { name, text } = await save(page, "Download HTML");
    expect(name).toMatch(/^report-.+\.html$/);

    // The file opens on its own, asks for nothing and runs nothing.
    const file = await context.newPage();
    const complaints: string[] = [];
    file.on("console", (m) => complaints.push(m.text()));
    file.on("request", (r) => complaints.push(r.url()));
    await file.setContent(text);
    await expect(file.getByText("Commands were left out.")).toBeVisible();
    await expect(file.locator("body")).toHaveCSS("background-color", "rgb(255, 255, 255)");
    expect(complaints).toEqual([]);
    await file.close();

    // It stays in the list until someone deletes it.
    await viewer(page).getByRole("button", { name: "All reports" }).click();
    await expect(viewer(page)).toBeHidden();
    const rows = page.getByRole("row").filter({ hasText: "Alerts" });
    await expect(rows.first()).toBeVisible();
    const fromList = page.waitForEvent("download");
    await rows.first().getByRole("button", { name: "Download PDF" }).click();
    expect((await fromList).suggestedFilename()).toBe(pdf.name);
    const before = await rows.count();
    await rows.first().getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await expect(rows).toHaveCount(before - 1);
});

test("a report outlives a lost answer and the page, and is made once", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    const asked: string[] = [];
    await page.route("**/hosts/*/reports", async (route) => {
        if (route.request().method() !== "POST") return route.fallback();
        asked.push((route.request().postDataJSON() as { id: string }).id);
        // The server gets the first request, the browser no answer.
        if (asked.length > 1) return route.fallback();
        await route.fetch();
        await route.abort("connectionreset");
    });
    await page.getByRole("button", { name: "Report", exact: true }).click();
    const dialog = page.getByTestId("host-report-dialog");
    await dialog.getByRole("button", { name: "Create report" }).click();
    await expect(dialog.getByText("The server did not answer. Try again: this does not make a second report.")).toBeVisible();
    await dialog.getByRole("button", { name: "Create report" }).click();
    await expect(report(page).getByRole("heading", { name: "Contents" })).toBeVisible();
    expect(asked).toHaveLength(2);
    expect(asked[1]).toBe(asked[0]);
    await expect(page).toHaveURL(new RegExp(`report=${asked[0]}$`));

    // Its task leads to it, and there is one.
    await page.goto(`/projects/default/activity/tasks/${asked[0]}`);
    await expect(page.getByRole("heading", { level: 1, name: "Make a host report" })).toBeVisible();
    await page.getByTestId("task-hosts-table").locator("tbody").getByRole("link").first().click();
    await expect(report(page).getByRole("heading", { name: "Contents" })).toBeVisible();
    const { reports } = (await (
        await fetch(`${backendURL}/api/v1/projects/default/hosts/${BASELINE_HOST_ID}/reports`, {
            headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        })
    ).json()) as { reports: { id: string }[] };
    expect(reports.filter((r) => r.id === asked[0])).toHaveLength(1);
});

test("a viewer sees in an admin's report what the views show them", async ({ page, browser }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await page.getByRole("button", { name: "Report", exact: true }).click();
    const dialog = page.getByTestId("host-report-dialog");
    await dialog.getByRole("checkbox", { name: "Packages" }).click();
    await dialog.getByRole("checkbox", { name: "Include commands" }).click();
    await dialog.getByRole("checkbox", { name: "Include environment values" }).click();
    await dialog.getByRole("button", { name: "Create report" }).click();
    const { name, text } = await save(page, "Download JSON");
    expect(name).toMatch(/^report-.+\.json$/);
    const data = JSON.parse(text);
    expect(data.host.id).toBe(BASELINE_HOST_ID);
    expect([data.commands, data.values]).toEqual([true, true]);
    const state = (r: typeof data) =>
        Object.fromEntries(r.sections.map((s: { section: string; state: string }) => [s.section, s.state]));
    expect(state(data).packages).toBe("left_out");
    expect(state(data).alerts).toBe("included");

    const other = await browser.newContext();
    const theirs = await other.newPage();
    await loginAsMember(theirs, "viewer");
    await theirs.goto(page.url());
    await expect(report(theirs).getByRole("row", { name: /^Logins/ })).toContainText("Not permitted");
    const seen = JSON.parse((await save(theirs, "Download JSON")).text);
    expect(state(seen).history).toBe("not_permitted");
    for (const section of ["environment", "processes"]) {
        if (state(data)[section] === "included") expect([section, state(seen)[section]]).toEqual([section, "not_permitted"]);
        expect(seen[section]).toBeUndefined();
    }
    await other.close();
});

test("an archived host has its page and its reports", async ({ page }) => {
    await fakeFleet(page);
    const archived = {
        id: "host-cache",
        project_id: "default",
        hostname: "cache-fra-01",
        os: "linux",
        approval_status: "approved",
        online: false,
        last_seen_at: "2026-09-01T08:00:00Z",
        archived_at: "2026-09-02T08:00:00Z",
        archived_reason: "Replaced",
    };
    await page.route("**/api/v1/projects/*/hosts/archived*", (r) => r.fulfill({ json: { hosts: [archived] } }));
    await page.route("**/api/v1/projects/*/hosts/host-cache", (r) => r.fulfill({ json: archived }));
    await page.route("**/api/v1/projects/*/hosts/host-cache/reports*", (r) =>
        r.fulfill({
            json: {
                reports: [
                    {
                        id: "r1",
                        host_id: "host-cache",
                        created_at_ms: Date.parse("2026-09-01T09:00:00Z"),
                        created_by: "u",
                        created_by_name: "ada",
                        commands: true,
                        values: false,
                        sections: ["Alerts", "SSH"],
                        section_ids: ["alerts", "ssh"],
                        size_bytes: 36_636,
                        can_delete: true,
                    },
                ],
                total: 1,
                retention_days: 0,
            },
        }),
    );
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/archived");
    await page.getByRole("link", { name: "cache-fra-01" }).click();
    await expect(page.getByTestId("host-header").getByText("Archived", { exact: true })).toBeVisible();
    await page.getByRole("link", { name: "Reports" }).first().click();
    await expect(page.getByText("Alerts, SSH; with commands")).toBeVisible();
    await expect(page.getByRole("button", { name: "Report", exact: true })).toBeEnabled();
});
