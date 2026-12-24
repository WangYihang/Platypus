import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

const HOSTS = "/projects/default/hosts";
const table = (page: Page) => page.getByTestId("hosts-table");
const names = (page: Page) => table(page).locator("tbody tr").getByRole("link");
const chips = (page: Page) => page.getByRole("list", { name: "Active filters" });
const bar = (page: Page) => page.getByTestId("selection-bar");

test.describe("the host table", () => {
    test.beforeEach(({ page }) => page.setViewportSize({ width: 1440, height: 900 }));

    test("sorts, filters and searches on the server, and a reload keeps it", async ({ page }) => {
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        await expect(names(page)).toHaveText(["ad-ams-01", "cache-fra-01", "web-fra-01"]);

        const host = page.getByRole("columnheader", { name: "Host" });
        await expect(host).toHaveAttribute("aria-sort", "ascending");
        await host.getByRole("button").focus();
        await page.keyboard.press("Enter");
        await expect(names(page)).toHaveText(["web-fra-01", "cache-fra-01", "ad-ams-01"]);
        await expect(host).toHaveAttribute("aria-sort", "descending");

        await page.getByRole("button", { name: "Status" }).click();
        await page.getByRole("menuitemcheckbox", { name: /Online/ }).click();
        await page.keyboard.press("Escape");
        await expect(names(page)).toHaveText(["web-fra-01", "ad-ams-01"]);
        await page.getByRole("searchbox", { name: "Search name, OS or IP" }).fill("192.0.2");
        await expect(names(page)).toHaveText(["web-fra-01"]);
        await expect(table(page).getByText("1 of 3 hosts")).toBeVisible();
        await expect(page).toHaveURL(`${HOSTS}?sort=hostname&desc=true&status=online&q=192.0.2`);

        await page.reload();
        await expect(names(page)).toHaveText(["web-fra-01"]);
        await expect(page.getByRole("searchbox")).toHaveValue("192.0.2");
        await expect(host).toHaveAttribute("aria-sort", "descending");
        await chips(page).getByRole("button", { name: "Remove filter Status Online" }).click();
        await expect(page).toHaveURL(`${HOSTS}?sort=hostname&desc=true&q=192.0.2`);

        await page.getByRole("button", { name: "Filter", exact: true }).click();
        await page.getByRole("menuitemcheckbox", { name: "Update available" }).click();
        await page.keyboard.press("Escape");
        await expect(page.getByText("No hosts match")).toBeVisible();
        await chips(page).getByRole("button", { name: "Remove filter Agent Update available" }).click();
        await expect(names(page)).toHaveCount(1);

        await page.getByRole("searchbox").fill("nothing-like-it");
        await expect(page.getByText("No hosts match")).toBeVisible();
        await page.getByRole("button", { name: "Clear filters" }).click();
        await expect(names(page)).toHaveCount(3);
    });

    test("remembers which columns are shown", async ({ page }) => {
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        await expect(names(page)).toHaveCount(3);
        await expect(page.getByRole("columnheader", { name: "Egress IP" })).toHaveCount(0);
        await expect(page.getByRole("columnheader", { name: "Machine ID" })).toHaveCount(0);
        await page.getByRole("button", { name: "Columns" }).click();
        await page.getByRole("menuitemcheckbox", { name: "CPU", exact: true }).click();
        await page.getByRole("menuitemcheckbox", { name: "Primary IP" }).click();
        await page.getByRole("menuitemcheckbox", { name: "Agent version" }).click();
        await page.keyboard.press("Escape");
        await page.reload();
        await expect(page.getByRole("columnheader", { name: "CPU" })).toBeVisible();
        await expect(page.getByRole("cell", { name: "8 cores" })).toBeVisible();
        await expect(page.getByRole("columnheader", { name: "Primary IP" })).toBeVisible();
        await expect(page.getByRole("columnheader", { name: "Agent version" })).toHaveCount(0);
    });

    test("shows what a host runs, where it is and how far away", async ({ page }) => {
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        const row = (name: string) => table(page).locator("tbody tr").filter({ has: page.getByRole("link", { name }) });
        await expect(row("web-fra-01")).toContainText("12 ms");
        await expect(row("web-fra-01")).toContainText("🇩🇪192.0.2.11");
        await expect(row("web-fra-01")).toContainText("Germany · Hesse · Frankfurt am Main · Hetzner Online");
        await expect(row("web-fra-01").getByText("Ubuntu 24.04 amd64").locator("svg")).toHaveAttribute("aria-hidden", "true");
        // It only has a private address.
        await expect(row("ad-ams-01")).not.toContainText("10.8.0.51");
        await expect(row("cache-fra-01")).not.toContainText(" ms");
        // Two lines keep clear of the borders; one line is as high as ever.
        const height = async (name: string) => (await row(name).boundingBox())!.height;
        const lines = (await row("web-fra-01").getByText("192.0.2.11").locator("xpath=ancestor::td/*").boundingBox())!.height;
        expect((await height("web-fra-01")) - lines).toBeGreaterThanOrEqual(6);
        expect(Math.round(await height("ad-ams-01"))).toBe(40);
        // The columns fit: the table is no scroller.
        const box = table(page).locator("table");
        expect(await box.evaluate((t: HTMLElement) => t.offsetWidth <= t.parentElement!.clientWidth)).toBe(true);
    });

    test("measures the latency of a real agent", async ({ page }) => {
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        const measured = /^(<1|\d+) ms$/;
        await expect(table(page).getByText(measured).first()).toBeVisible({ timeout: 40_000 });
        await names(page).first().click();
        await expect(page.getByTestId("host-header")).toContainText(/Online\s*Latency (<1|\d+) ms/);
    });

    test("selects over all pages only on request, and tags what is selected", async ({ page }) => {
        const { calls } = await fakeFleet(page, { more: 120 });
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        await expect(names(page)).toHaveCount(100);
        await page.getByRole("checkbox", { name: "Select all loaded rows" }).click();
        await expect(bar(page)).toContainText("100 selected");
        await bar(page).getByRole("button", { name: "Select all 123 hosts" }).click();
        await expect(bar(page)).toContainText("123 selected");
        await bar(page).getByRole("button", { name: "Tag…" }).click();

        const dialog = page.getByRole("dialog", { name: "Tag 123 hosts" });
        await dialog.getByLabel("Tag key").fill("patched");
        await dialog.getByRole("button", { name: "Add tag" }).click();
        await expect(dialog).toBeHidden();
        expect(calls).toContain("POST /hosts/bulk/tags");
        await expect(table(page).getByRole("button", { name: "patched" }).first()).toBeVisible();

        await bar(page).getByRole("button", { name: "Clear" }).click();
        await page.getByTestId("load-more").click();
        await expect(names(page)).toHaveCount(123);
    });

    test("the other bulk actions open on the selected hosts", async ({ page }) => {
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        await page.getByRole("checkbox", { name: "Select web-fra-01" }).click();
        await page.getByRole("checkbox", { name: "Select ad-ams-01" }).click();
        for (const [action, id, text] of [
            ["Run command…", "bulk-exec-dialog", "2 of 2 hosts selected"],
            ["Upgrade…", "bulk-upgrade-dialog", "2 of 2 hosts selected"],
            ["Install plugin…", "bulk-install-dialog", "Install a plugin"],
        ]) {
            await bar(page).getByRole("button", { name: action }).click();
            const dialog = page.getByTestId(id);
            await expect(dialog).toContainText(text);
            await page.keyboard.press("Escape");
            await expect(dialog).toBeHidden();
        }
        await expect(bar(page)).toContainText("2 selected");
    });

    test("tags a real host and filters by the tag", async ({ page }) => {
        const tag = `e2e-${Date.now().toString(36)}`;
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        await names(page).first().waitFor();
        await table(page).locator("tbody").getByRole("checkbox").first().click();
        await bar(page).getByRole("button", { name: "Tag…" }).click();
        const dialog = page.getByRole("dialog", { name: "Tag 1 host" });
        await dialog.getByLabel("Tag key").fill(tag);
        await dialog.getByLabel("Tag value").fill("yes");
        await dialog.getByRole("button", { name: "Add tag" }).click();
        await bar(page).getByRole("button", { name: "Clear" }).click();
        await table(page).getByRole("button", { name: `${tag}=yes` }).click();
        await expect(page).toHaveURL(`${HOSTS}?tag=${tag}%3Dyes`);
        await expect(chips(page)).toContainText(`${tag}=yes`);
        await expect(names(page)).toHaveCount(1);
        await page.reload();
        await expect(names(page)).toHaveCount(1);

        // The filter's own menu acts on every host it matches.
        await page.getByTestId("bulk-actions").click();
        await page.getByRole("menuitem", { name: "Tag…" }).click();
        const again = page.getByRole("dialog", { name: "Tag 1 host" });
        await again.getByRole("radio", { name: "Remove" }).click();
        await again.getByRole("combobox", { name: "Tag to remove" }).click();
        await page.getByRole("option", { name: `${tag} (1 host)` }).click();
        await again.getByRole("button", { name: "Remove tag" }).click();
        await expect(page.getByText("No hosts match")).toBeVisible();
    });

    test("stacks the rows on a phone", async ({ page }) => {
        await page.setViewportSize({ width: 390, height: 844 });
        await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        const rows = table(page).getByRole("listitem").filter({ has: page.getByRole("link") });
        await expect(rows).toHaveCount(3);
        await expect(table(page).locator("table")).toHaveCount(0);
        await expect(rows.first()).toContainText("ad-ams-01");
        await expect(rows.first()).toContainText("Online");
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
        await page.getByRole("button", { name: "Filters" }).click();
        await page.getByRole("checkbox", { name: "Offline" }).click();
        await expect(rows).toHaveCount(1);
        await page.getByRole("checkbox", { name: "Select cache-fra-01" }).click();
        await expect(bar(page)).toContainText("1 selected");
    });

    test("decides on a waiting host above the list", async ({ page }) => {
        const { calls } = await fakeFleet(page);
        await loginAsAdmin(page);
        await page.goto(HOSTS);
        const waiting = page.getByTestId("pending-host");
        await expect(waiting).toContainText("edge-sin-03");
        await waiting.getByRole("button", { name: "Approve" }).click();
        await expect(waiting).toHaveCount(0);
        await expect(names(page)).toContainText(["edge-sin-03"]);
        expect(calls).toContain("POST /hosts/host-pending/approve");
    });
});
