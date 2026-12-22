import { test } from "@playwright/test";

import { loginAsAdmin } from "../../fixtures/auth";
import { caption, pause } from "../../fixtures/demo";

// 07-marketplace — narrated walk through the new global Marketplace
// tab shipped with the plugin runtime work. The dev server has no
// plugin index (PLATYPUS_PLUGIN_INDEX), so the answers are made up.
test("walk: open the marketplace tab and refresh the catalog", async ({ page }) => {
    const status = { last_fetched_unix: 1_700_000_000, last_status: "ok", plugin_count: 1 };
    const plugin = {
        plugin_id: "com.example.nginx-status",
        version: "1.0.0",
        name: "nginx status",
        author: "Example",
        license: "MIT",
        description: "Connections and requests of nginx.",
        capabilities: ["net.http"],
    };
    await page.route("**/api/v1/marketplace/status", (route) => route.fulfill({ json: { configured: true, status } }));
    await page.route("**/api/v1/marketplace/refresh", (route) => route.fulfill({ json: { plugin_count: 1 } }));
    await page.route("**/api/v1/marketplace/plugins*", (route) => route.fulfill({ json: { plugins: [plugin] } }));
    await loginAsAdmin(page);
    await pause(page, 800);

    await caption(
        page,
        "Marketplace is a global tab — pick plugins to install on any host.",
        1500,
    );
    await page.getByRole("link", { name: /^Marketplace$/ }).click();
    await pause(page, 1000);

    await caption(
        page,
        "The catalog is a SQLite mirror of the platypus-plugins git index.",
        1600,
    );
    await pause(page, 600);

    await caption(
        page,
        "Sync index hits the index URL and rebuilds the cache (admin only).",
        1500,
    );
    await page.getByRole("button", { name: /^Sync index$/ }).click();
    await pause(page, 1500);

    await caption(
        page,
        "Search filters the latest version of every plugin by name.",
        1400,
    );
    const search = page.getByPlaceholder(/Search by plugin name/i);
    await search.click();
    await search.pressSequentially("nginx", { delay: 80 });
    await pause(page, 1200);

    await caption(
        page,
        "Each card shows declared capabilities — the operator confirms grants on install.",
        1800,
    );
    await pause(page, 1500);
});
