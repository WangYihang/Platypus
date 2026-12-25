import { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin, openBaselineHost } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";

// openShellCount counts the audited shell opens: every terminal adds one,
// next to its recording.
async function openShellCount(): Promise<number> {
    const project = (JSON.parse(process.env.PLATYPUS_E2E_PROJECTS!) as { slug: string; id: string }[])
        .find((p) => p.slug === "default")!.id;
    const r = await fetch(
        `${backendURL}/api/v1/projects/${project}/recordings?limit=1`,
        { headers: { Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` } },
    );
    expect(r.ok).toBe(true);
    return ((await r.json()) as { total: number }).total;
}

const openButton = (page: Page) =>
    page.getByTestId("shell-content-frame").getByRole("button", { name: "Open terminal", exact: true });

// A terminal is a real, recorded and audited shell on the host, so it
// opens only when asked for (#524); once open it survives view switches
// and collapsing the dock.
test("a terminal opens on click only, and then stays open", async ({ page }) => {
    await loginAsAdmin(page);
    const before = await openShellCount();
    await openBaselineHost(page);
    // The host is reachable: this is when a shell used to open by itself.
    await expect(openButton(page)).toBeEnabled({ timeout: 15_000 });
    await expect(page.getByText("etc", { exact: true })).toBeVisible({ timeout: 15_000 });
    await page.getByTestId("host-view-info").click();
    await page.waitForTimeout(1_500); // time for a shell to open, which must not happen
    await expect(page.locator(".xterm")).toHaveCount(0);
    expect(await openShellCount()).toBe(before);

    await openButton(page).click();
    const rows = page.locator(".xterm-rows").first();
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });
    await page.locator(".xterm-helper-textarea").first().focus();
    await page.keyboard.type("echo still-$((40+2))\n");
    await expect(rows).toContainText("still-42", { timeout: 10_000 });

    await page.getByTestId("host-view-files").click();
    await expect(rows).toContainText("still-42");
    await page.getByRole("button", { name: "Collapse the panel" }).click();
    await expect(page.getByTestId("terminal-dock")).toHaveAttribute("data-open", "false");
    await page.getByRole("button", { name: "Expand the panel" }).click();
    await expect(rows).toContainText("still-42");
    await expect(page.locator(".xterm")).toHaveCount(1);
    expect(await openShellCount()).toBe(before + 1);
});
