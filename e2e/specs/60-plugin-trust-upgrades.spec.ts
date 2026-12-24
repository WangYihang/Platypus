import type { Page, Route } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeTasks } from "../fixtures/tasks";
import { BASELINE_AGENT_ID, BASELINE_HOST_ID } from "../fixtures/env";

// Plugin publisher trust and upgrades in the web UI (#475).
//
// The publishers page runs against the real backend: the system key
// is always listed, and trusting a generated key goes through the
// real PUT/DELETE routes. The e2e env has no marketplace index and no
// signed third-party plugin, so the upgrade flows stub the plugin
// list, the updates overview, the version list, the preview and the
// upgrade calls with page.route; they check what the UI sends (the
// approval and the reviewed digest), not the server's upgrade logic,
// which the Go tests cover.

// A key from agentplugin.GenerateKeyPair (key id c5eea69eb5a9a8a0).
const PUB_LINE = "RWTF7qaetamooN2dBV21sRsESKXr2LeGIVNziI8hD0M91PQB3qmlIc3I";
const KEY_ID = "c5eea69eb5a9a8a0";

const PLUGIN = "com.acme.disk-monitor";
const ACME_KEY = "abcdef1234567890";
const DIGEST = "3f2a9c1d5e7b8a6f4c2d0e1f3a5b7c9d";

const scopeChange = {
    plugin_id: PLUGIN,
    from_version: "1.4.2",
    to_version: "1.5.0",
    known: true,
    to_key_id: ACME_KEY,
    from_key_id: ACME_KEY,
    added_families: ["net.http"],
    widened: { "fs.read": ["/var/log/**"] },
    narrowed: { exec: ["df"] },
    newly_declared: ["net.http"],
    granted_capabilities: ["fs.read", "net.http"],
    widens: true,
    digest: DIGEST,
};

function json(route: Route, body: unknown, status = 200) {
    return route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
}

// stubPlugins answers the plugin routes of the baseline agent and the
// project's updates overview as if it ran disk-monitor 1.4.2 and the
// marketplace listed 1.5.0 from the same key.
async function stubPlugins(page: Page, sent: { upgrade?: unknown; bulk?: unknown }) {
    await page.route(/\/api\/v1\/projects\/[^/]+\/agents\/[^/]+\/plugins$/, (route) =>
        json(route, {
            plugins: [
                {
                    id: PLUGIN,
                    name: "Disk Monitor",
                    version: "1.4.2",
                    author: "Acme Corp",
                    enabled: true,
                    granted_capabilities: ["fs.read"],
                    install_unix: 1714737600,
                    publisher_key_id: ACME_KEY,
                    publisher_status: "trusted",
                    methods: ["report"],
                },
            ],
        }),
    );
    await page.route(/\/agents\/[^/]+\/plugin_reports$/, (route) => json(route, { plugins: [{ id: PLUGIN, name: "Disk Monitor" }] }));
    await page.route(/\/api\/v1\/projects\/[^/]+\/plugins\/updates(\?.*)?$/, (route) =>
        json(route, {
            plugins: [
                {
                    plugin_id: PLUGIN,
                    publisher_key_id: ACME_KEY,
                    publisher_status: "trusted",
                    installed: [{ version: "1.4.2", hosts: 1 }],
                    latest_version: "1.5.0",
                    hosts_behind: 1,
                    behind_agent_ids: [BASELINE_AGENT_ID],
                },
            ],
        }),
    );
    await page.route(/\/api\/v1\/marketplace\/plugins\/[^/]+\/versions$/, (route) =>
        json(route, {
            versions: ["1.5.0", "1.4.2"].map((version) => ({
                plugin_id: PLUGIN,
                version,
                name: "Disk Monitor",
                author: "Acme Corp",
                license: "MIT",
                homepage: "",
                description: "Watches disk usage",
                latest_version: "1.5.0",
                publisher_key_id: ACME_KEY,
                wasm_url: "",
                signature_url: "",
            })),
        }),
    );
    await page.route(/\/plugins\/[^/]+\/upgrade_preview$/, (route) =>
        json(route, {
            plugin_id: PLUGIN,
            from_version: "1.4.2",
            to_version: "1.5.0",
            direction: "upgrade",
            publisher: { key_id: ACME_KEY, status: "trusted", allowed: true },
            compatible: true,
            scope_change: scopeChange,
            needs_approval: true,
        }),
    );
    await page.route(/\/plugins\/[^/]+\/upgrade$/, (route) => {
        sent.upgrade = route.request().postDataJSON();
        return json(route, {
            status: "installed",
            plugin_id: PLUGIN,
            version: "1.5.0",
            from_version: "1.4.2",
            progress: [],
            scope_change: scopeChange,
        });
    });
    // The task it leads to is one of fakeTasks.
    await page.route(/\/agents\/bulk\/upgrade_plugin$/, (route) => {
        sent.bulk = route.request().postDataJSON();
        return json(route, { id: "task-plugin" }, 202);
    });
}

test.describe("plugin publishers and upgrades", () => {
    test("admin trusts and stops trusting a publisher key", async ({ page }) => {
        await loginAsAdmin(page);
        await page.goto("/admin/plugin-publishers");
        await expect(page.getByRole("link", { name: "Plugin publishers" })).toHaveAttribute("aria-current", "page");

        const table = page.getByTestId("plugin-publishers-table");
        await expect(table.locator('[data-testid="publisher-badge"][data-status="system"]')).toBeVisible();
        await expect(page.getByTestId("allow-unknown-switch")).toBeEnabled();

        await page.getByTestId("trust-publisher").click();
        const dialog = page.getByRole("dialog");
        await dialog.getByLabel(/public key/i).fill(PUB_LINE);
        await expect(dialog.getByText(KEY_ID)).toBeVisible();
        await dialog.getByLabel(/^name/i).fill("Acme e2e");
        await dialog.getByRole("button", { name: "Trust key" }).click();
        await expect(dialog).toBeHidden();

        const row = table.locator("tbody tr").filter({ has: page.getByTestId(`publisher-${KEY_ID}`) });
        await expect(row.getByTestId("publisher-badge")).toHaveAttribute("data-status", "trusted");
        await expect(row).toContainText("Acme e2e");

        await page.getByTestId(`untrust-${KEY_ID}`).click();
        await page.getByRole("alertdialog").getByRole("button", { name: "Stop trusting" }).click();
        await expect(row.getByTestId("publisher-badge")).toHaveAttribute("data-status", "unknown");
    });

    test("host upgrade shows the scope change and sends the approved digest", async ({ page }) => {
        test.skip(!BASELINE_HOST_ID, "needs the baseline agent");
        const sent: { upgrade?: unknown } = {};
        await stubPlugins(page, sent);
        await loginAsAdmin(page);
        await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/plugins`);

        await expect(page.getByTestId("publisher-badge").first()).toHaveAttribute("data-status", "trusted");
        await page.getByTestId(`plugin-update-${PLUGIN}`).click();

        const dialog = page.getByTestId("upgrade-plugin-dialog");
        const change = dialog.getByTestId("scope-change");
        await expect(change).toContainText("Newly granted: net.http");
        await expect(change).toContainText("fs.read reaches more: /var/log/**");
        const go = dialog.getByTestId("scope-approval-go");
        await expect(go).toBeDisabled();
        await dialog.getByTestId("scope-approval-check").click();
        await expect(go).toBeEnabled();

        await go.click();
        await expect(dialog).toBeHidden();
        expect(sent.upgrade).toMatchObject({ version: "1.5.0", confirm_scope_change: true, scope_digest: DIGEST });
    });

    test("shows what a plugin with a report found", async ({ page }) => {
        test.skip(!BASELINE_HOST_ID, "needs the baseline agent");
        await stubPlugins(page, {});
        let asked: unknown;
        await page.route(/\/agents\/bulk\/plugin_call$/, (route) => {
            asked = route.request().postDataJSON();
            const found = { disks: [{ level: "critical", name: "sda", size_bytes: 2048 }] };
            const payload = Buffer.from(JSON.stringify(found)).toString("base64");
            return json(route, { results: [{ agent_id: BASELINE_AGENT_ID, ok: true, payload }] });
        });
        await loginAsAdmin(page);
        await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/plugins`);
        await page.getByRole("link", { name: "Show report" }).click();

        await expect(page.getByRole("heading", { name: "Report of Disk Monitor" })).toBeVisible();
        await expect(page.getByRole("row", { name: "Critical sda 2.0 KiB" })).toBeVisible();
        expect(asked).toMatchObject({ agent_ids: [BASELINE_AGENT_ID], plugin_id: PLUGIN, method: "report" });
    });

    test("fleet plugin updates panel upgrades the hosts behind", async ({ page }) => {
        test.skip(!BASELINE_AGENT_ID, "needs the baseline agent");
        const sent: { bulk?: unknown } = {};
        await stubPlugins(page, sent);
        await fakeTasks(page);
        await loginAsAdmin(page);
        await page.goto("/projects/default/hosts");

        const panel = page.getByTestId("plugin-updates-panel");
        await expect(panel.getByTestId(`plugin-update-row-${PLUGIN}`)).toContainText("1.5.0");

        await panel.getByTestId(`plugin-update-all-${PLUGIN}`).click();
        const dialog = page.getByTestId("bulk-plugin-upgrade-dialog");
        await expect(dialog.getByTestId(`bulk-target-${BASELINE_HOST_ID}`)).toBeVisible();
        await dialog.getByRole("button", { name: "Upgrade on 1 host…" }).click();
        await page.getByRole("alertdialog").getByRole("button", { name: "Upgrade" }).click();

        // A change that widens waits for approval on the task's page
        // (73-bulk-tasks.spec.ts), grouped by digest.
        await expect(page).toHaveURL(/\/activity\/tasks\/task-plugin$/);
        await expect(page.getByTestId("scope-change").first()).toContainText("Newly granted: net.http");
        expect(sent.bulk).toEqual({
            agent_ids: [BASELINE_AGENT_ID],
            plugin_id: PLUGIN,
            version: "1.5.0",
            selector: `plugin_updates:${PLUGIN}`,
            async: true,
        });
    });
});
