import type { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember, openBaselineHost } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The command palette (#529): every page, host and view, and the actions the
// role allows. The best match is selected and in sight.
const H = "/projects/default/hosts";

async function search(page: Page, query: string) {
    await page.keyboard.press("Control+k");
    await page.getByPlaceholder(/^Go to a page/).fill(query);
}
const selected = (page: Page) => page.getByRole("option", { selected: true });

test("goes to pages, hosts, views and projects", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/overview");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    for (const [query, label, url] of [
        ["members", "Members", "/projects/default/settings/members"],
        ["web-fra", "web-fra-01", `${H}/host-web/info`],
        ["logins", "Logins", `${H}/host-web/logins`],
        ["cache ssh", "cache-fra-01: SSH", `${H}/host-cache/ssh`],
        ["tokens", "Enrollment tokens", `${H}/enrollment/tokens`],
        ["server status", "Server status", "/admin/server"],
        ["staging", "Staging", "/projects/staging/overview"],
    ]) {
        // A project opens at the section of the page that is shown.
        if (label === "Staging") await expect(page.getByRole("heading", { level: 1, name: "Server status" })).toBeVisible();
        await search(page, query);
        await expect(selected(page)).toContainText(label);
        await expect(selected(page)).toBeInViewport({ ratio: 1 });
        await page.keyboard.press("Enter");
        await expect(page).toHaveURL(url);
        await expect(page.getByRole("dialog")).toHaveCount(0);
    }
});

test("finds hosts outside of a project", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    const host = page.getByTestId("host-switcher-trigger");
    await expect(host).not.toHaveText(/^(Host)?$/); // until its name is loaded
    const name = await host.innerText();
    await page.goto("/projects");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await search(page, name);
    // The host itself: a guide with the same word may be there sooner.
    await page.locator('[role=option][data-value^="host-"]').filter({ hasText: name }).first().click();
    await expect(page).toHaveURL(new RegExp(`${H}/[^/]+/info`));
});

test("a longer list scrolls back to the best match as one types", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/host-web/info`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.keyboard.press("Control+k");
    const box = page.getByPlaceholder(/^Go to a page/);
    await expect(box).toBeFocused();
    for (let i = 0; i < 25; i++) await page.keyboard.press("ArrowDown");
    await box.pressSequentially("e");
    await expect(page.getByRole("option").first()).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("option").first()).toBeInViewport({ ratio: 1 });
});

test("runs actions", async ({ page }) => {
    await loginAsAdmin(page);
    await openBaselineHost(page);
    await expect(page.getByRole("button", { name: "Open terminal", exact: true })).toBeEnabled({ timeout: 15_000 });
    await search(page, "open terminal");
    await expect(selected(page)).toHaveText(/^Open terminal on /);
    await page.keyboard.press("Enter");
    await expect(page.getByTestId("terminal-started-shell")).toBeVisible({ timeout: 15_000 });

    await page.getByTestId("top-bar-search").click();
    await page.keyboard.type("enroll agent");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(`${H}?enroll=1`);
    await expect(page.getByRole("dialog")).toBeVisible();
});

test("offers a viewer nothing they cannot do", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto("/projects/default/hosts");
    await expect(page.getByTestId("hosts-table").getByText("web-fra-01")).toBeVisible();
    for (const query of ["open terminal", "enroll agent", "data collection", "admin"]) {
        await search(page, query);
        // The guides are for everyone.
        const guides = page.getByRole("group", { name: "Guides" }).getByRole("option");
        await expect(guides.first()).toBeVisible();
        expect(await page.getByRole("option").count()).toBe(await guides.count());
        await page.keyboard.press("Escape");
    }
    await search(page, "web-fra");
    await expect(selected(page)).toContainText("web-fra-01");
});
