import { Page, expect } from "@playwright/test";

import {
    ADMIN_PASSWORD,
    ADMIN_USERNAME,
    BASELINE_HOST_ID,
    backendURL,
    baseURL,
} from "./env";
import { listProjects, postJSON } from "./api";

// loginAsAdmin drives the login UI (NOT the API) so the post-login
// state is authentic. Lands on /projects on success.
export async function loginAsAdmin(page: Page, server = backendURL): Promise<void> {
    await page.goto(`${baseURL}/login`);
    await fillLogin(page, ADMIN_USERNAME, ADMIN_PASSWORD, server);
    await expect(page).toHaveURL(/\/projects/, { timeout: 15_000 });
}

// fillLogin logs in on the login page that is open, wherever that leads.
export async function fillLogin(
    page: Page,
    username = ADMIN_USERNAME,
    password = ADMIN_PASSWORD,
    server = backendURL,
): Promise<void> {
    // Make sure we're on the Log-in tab (default), then fill via labels —
    // antd Input.Password's nested wrapper makes positional input lookups
    // brittle, but the antd Form labels are stable.
    await page.getByLabel("Server URL", { exact: true }).fill(server);
    await page.getByLabel("Username", { exact: true }).fill(username);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByRole("button", { name: "Log in", exact: true }).click();
}

// loginAsMember logs in as a user of its own with this role, on the server
// and in the default project.
export async function loginAsMember(page: Page, role: "viewer" | "operator"): Promise<void> {
    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const project = (await listProjects(backendURL, token)).find((p) => p.slug === "default")!;
    const username = `${role}-${Date.now().toString(36)}`;
    const user = await postJSON<{ id: string }>(
        `${backendURL}/api/v1/users`,
        { username, password: ADMIN_PASSWORD, role },
        token,
    );
    await postJSON(`${backendURL}/api/v1/projects/${project.id}/members`, { user_id: user.id, role }, token);
    await page.goto(`${baseURL}/login`);
    await fillLogin(page, username, ADMIN_PASSWORD);
    await expect(page).toHaveURL(/\/projects/, { timeout: 15_000 });
}

// openBaselineHost navigates to the baseline agent's host page.
//
// Prefer this over clicking `tbody tr` .first() in the fleet table:
// the table can hold rows for agents that specs spawned and killed,
// and those hosts have no system plugins installed, so every /fs/list
// against them 502s. Which row sorts first is not something a spec
// should be betting on.
//
// Falls back to the old first-row click when globalSetup did not
// publish an id, so this keeps working if the suite is ever driven
// against an externally-provisioned backend.
export async function openBaselineHost(
    page: Page,
    opts: { projectSlug?: string; origin?: string } = {},
) {
    const slug = opts.projectSlug ?? "default";
    if (BASELINE_HOST_ID) {
        const prefix = opts.origin ?? "";
        await page.goto(`${prefix}/projects/${slug}/hosts/${BASELINE_HOST_ID}/files`);
        return;
    }
    await page.getByRole("link", { name: /^Hosts$/ }).click();
    await page.getByTestId("hosts-table").locator("table tbody tr").first().click();
}
