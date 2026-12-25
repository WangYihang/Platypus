import { expect, test } from "../fixtures/test";

import { loginAsAdmin } from "../fixtures/auth";

// The e2e server has no plugin index, like a fresh deployment.
test("an empty marketplace says that none is set up", async ({ page }) => {
    await loginAsAdmin(page);
    await page.getByRole("link", { name: /^Marketplace$/ }).click();
    await expect(page).toHaveURL(/\/marketplace$/);
    await expect(page.getByRole("heading", { name: /^Marketplace$/ })).toBeVisible();
    await expect(page.getByText("No plugin marketplace is set up")).toBeVisible();
    const opened = page.waitForEvent("popup");
    await page.getByRole("link", { name: "How to set one up" }).click();
    await expect((await opened).getByRole("heading", { name: "Setting up a marketplace" })).toBeInViewport();
    // There is nothing to sync from, nor to search.
    await expect(page.getByRole("button", { name: "Sync index" })).toHaveCount(0);
    await expect(page.getByRole("textbox")).toHaveCount(0);
});

test("an index that cannot be fetched is reported, and can be fetched again", async ({ page }) => {
    let failed = true;
    await page.route("**/api/v1/marketplace/status", (route) =>
        route.fulfill({
            json: {
                configured: true,
                status: { last_fetched_unix: 1_700_000_000, plugin_count: 0, ...(failed ? { last_status: "http_error", last_error: "fetch: HTTP 404" } : { last_status: "ok" }) },
            },
        }),
    );
    await page.route("**/api/v1/marketplace/refresh", (route) => {
        failed = false;
        return route.fulfill({ json: { plugin_count: 0 } });
    });
    await loginAsAdmin(page);
    await page.goto("/marketplace");
    await expect(page.getByText("fetch: HTTP 404")).toBeVisible();
    await page.getByRole("button", { name: "Sync index" }).click();
    await expect(page.getByText("No plugins yet")).toBeVisible();
});

// The directory is not open yet, so the server's answers are made up.
test("an admin turns the official directory on", async ({ page }) => {
    let on = false;
    await page.route("**/api/v1/marketplace/status", (route) =>
        route.fulfill({
            json: {
                configured: on,
                official: on,
                official_available: true,
                status: on ? { last_fetched_unix: 1_700_000_000, plugin_count: 1, last_status: "ok", signed_at_unix: 1_700_000_000 } : "never_synced",
            },
        }),
    );
    await page.route("**/api/v1/admin/settings/plugins.official_index", (route) => {
        on = route.request().postDataJSON().value === true;
        return route.fulfill({ json: {} });
    });
    await page.route("**/api/v1/marketplace/refresh", (route) => route.fulfill({ json: { plugin_count: 1 } }));
    await page.route("**/api/v1/marketplace/plugins*", (route) =>
        route.fulfill({
            json: {
                plugins: on
                    ? [{ plugin_id: "io.github.anna.disk", version: "1.0.0", latest_version: "1.0.0", name: "Disk health", description: "Reads the SMART values", author: "Anna", license: "MIT", homepage: "", publisher_key_id: "ab", capabilities: [], tags: [] }]
                    : [],
            },
        }),
    );
    await loginAsAdmin(page);
    await page.goto("/marketplace");
    await page.getByRole("button", { name: "Use the official directory" }).click();
    await expect(page.getByText(/signed by Platypus on/)).toBeVisible();
    await expect(page.getByText("Disk health")).toBeVisible();
});
