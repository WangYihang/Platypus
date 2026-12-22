import { existsSync } from "node:fs";

import { loginAsAdmin } from "../fixtures/auth";
import { backendURL, BASELINE_HOST_ID } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// What a host used over time (#553).
//
// PLATYPUS_E2E_SLOW=1 also waits for a real alert to open and to resolve,
// about 4 minutes: a step before a release (docs/releasing.md).
const SLOW = !!process.env.PLATYPUS_E2E_SLOW;

test("a real agent's usage reaches the page and the host list", async ({ page }) => {
    // A record a minute, and the first one takes that long.
    test.setTimeout(240_000);
    await loginAsAdmin(page);
    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/usage`);
    await page.getByRole("tab", { name: "1 hour" }).click();
    for (const chart of [/^CPU: CPU last \d+(\.\d)?%/, /^Memory: Memory last \d+(\.\d)?%/, /^Load, 1 minute: Load last \d/, /^Disks: \/.* last \d+/]) {
        await expect(page.getByRole("figure", { name: chart })).toBeVisible({ timeout: 150_000 });
    }
    await expect(page.getByText("newer agent")).toHaveCount(0);

    // Linux has the pressure, unless the kernel runs without it.
    const project = (JSON.parse(process.env.PLATYPUS_E2E_PROJECTS!) as { slug: string; id: string }[]).find((p) => p.slug === "default")!;
    const res = await page.request.get(`${backendURL}/api/v1/projects/${project.id}/hosts/${BASELINE_HOST_ID}/metrics`, {
        headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
    });
    const { points, oom_kills } = await res.json();
    expect(oom_kills).toEqual(expect.any(Array));
    if (existsSync("/proc/pressure/cpu")) expect(points.at(-1).cpu_pressure.avg).toBeGreaterThanOrEqual(0);

    await page.goto("/projects/default/hosts");
    await page.getByRole("button", { name: "Columns" }).click();
    await page.getByRole("menuitemcheckbox", { name: "CPU used" }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("progressbar", { name: "CPU used" }).first()).toBeVisible();
});

test("the charts have gaps, ranges and a reading under the pointer", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-web/info");
    await page.getByRole("link", { name: "Usage" }).click();
    const cpu = page.getByRole("figure", { name: /^CPU/ });
    // The line starts anew after the two hours without the agent.
    const line = cpu.locator("path.recharts-line-curve");
    await expect.poll(async () => (await line.getAttribute("d"))?.match(/M/g)?.length).toBe(2);
    await expect(page.getByText(/^Less full: \/home 13%/)).toBeVisible();
    await expect(page.getByRole("figure", { name: /^Waiting for: CPU last/ })).toBeVisible();
    const ended = page.getByRole("region", { name: "Ended for lack of memory" });
    await expect(ended.getByRole("listitem")).toHaveText([/node with 511 MB in container 5fd0a1c3b2e4, at the memory limit/, /postgres with 3\.40 GB/]);

    await cpu.locator("svg").first().hover();
    await expect(cpu.getByText(/^CPU, at most \d+%/)).toBeVisible();

    await page.getByRole("tab", { name: "30 days" }).click();
    await expect(cpu.getByText(/^\d+ [A-Z][a-z]{2}$/).first()).toBeVisible();
});

test("an agent that is too old says so", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/usage");
    await expect(page.getByText("Recording usage needs a newer agent")).toBeVisible();
    await expect(page.getByText("No usage recorded")).toBeVisible();
});

test("a rule on usage is added, previewed, changed and deleted; its alert opens and resolves", async ({ page }) => {
    if (SLOW) test.setTimeout(480_000);
    await loginAsAdmin(page);
    await page.goto("/projects/default/alerts/rules");
    await page.getByRole("button", { name: "Add rule" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("combobox", { name: "Watch for" }).click();
    await page.getByRole("option", { name: "High usage" }).click();
    await dialog.getByLabel("Name").fill("Any disk in use");
    await dialog.getByLabel("Used, at least %").fill("5");
    await dialog.getByLabel("For minutes").fill("1");
    await expect(dialog.getByText("A disk of a host is 5% used or more for a minute. The alert ends below 3%.")).toBeVisible();
    await dialog.getByRole("button", { name: "Preview on stored data" }).click();
    await expect(dialog.getByTestId("alert-rule-preview")).toContainText(/\d+ alerts? now/);
    await dialog.getByRole("button", { name: "Add rule" }).click();
    await expect(page.getByRole("switch", { name: "Any disk in use" })).toBeChecked();

    const alert = page.getByTestId("alerts-table").locator("tbody tr").filter({ hasText: /Disk \/.* is \d+% full/ });
    if (SLOW) {
        // The rule wants a whole minute after it is on, and the server looks
        // once a minute.
        await page.goto("/projects/default/alerts/list?state=open");
        await expect(alert.first()).toBeVisible({ timeout: 240_000 });
        await page.goto("/projects/default/alerts/rules");
    }

    // The disk of the machine running this cannot be emptied: the limit moves.
    await page.getByRole("button", { name: "Edit Any disk in use" }).click();
    await dialog.getByLabel("Used, at least %").fill("100");
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText("A disk of a host is 100% used or more for a minute.")).toBeVisible();
    if (SLOW) {
        await page.goto("/projects/default/alerts/list?state=resolved");
        await expect(alert.first()).toBeVisible({ timeout: 180_000 });
        await alert.first().getByRole("button", { name: "Details" }).click();
        await expect(page.getByText(/Down to \d+%\.$/)).toBeVisible();
        await page.goto("/projects/default/alerts/rules");
    }

    await page.getByRole("button", { name: "Delete Any disk in use" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete rule" }).click();
    await expect(page.getByRole("switch", { name: "Any disk in use" })).toHaveCount(0);
});
