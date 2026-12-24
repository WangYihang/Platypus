import { AxeBuilder } from "@axe-core/playwright";

import { loginAsAdmin } from "../fixtures/auth";
import { expect, test } from "../fixtures/test";

// The API reference under Help (#663), from the description that the server has of itself.

test("a link to a route opens it, and the search finds another", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/help/api-reference/hosts#list_hosts");
    const route = page.getByRole("region", { name: "List a project's hosts", exact: true });
    await expect(route.getByRole("heading", { level: 2 })).toBeInViewport();
    await route.getByRole("tab", { name: "Go", exact: true }).click();
    await expect(route.getByRole("tab", { name: "Go", exact: true })).toHaveAttribute("aria-selected", "true");

    await page.getByRole("searchbox", { name: "Search the routes" }).fill("run command host");
    await page.getByRole("link", { name: /^Run a command on a host/ }).click();
    await expect(page).toHaveURL(/\/help\/api-reference\/agents#exec$/);
    await expect(page.getByRole("heading", { name: "Run a command on a host" })).toBeInViewport();
});

test("nothing is in the way of a screen reader, a keyboard or a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await loginAsAdmin(page);
    for (const at of ["", "/hosts"]) {
        await page.goto(`/help/api-reference${at}`);
        await expect(page.getByRole("article").getByRole("heading", { level: 1 })).toBeVisible();
        // The rule is still tried out by axe, and is about the user menu.
        const { violations } = await new AxeBuilder({ page }).disableRules("label-content-name-mismatch").analyze();
        expect(violations.map((v) => `${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    }
});
