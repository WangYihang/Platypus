import type { Page } from "@playwright/test";

import { listProjects } from "../fixtures/api";
import { confirmIdentity, fillLogin, loginAsAdmin, postAsAdmin } from "../fixtures/auth";
import { backendURL, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Access to chosen projects from one place (#563).

const PASSWORD = "correct-horse-battery";
const unique = (name: string) => `${name}-${Date.now().toString(36)}`;

async function choose(page: Page, box: string, option: string) {
    await page.getByRole("combobox", { name: box, exact: true }).click();
    await page.getByRole("option", { name: option, exact: true }).click();
}

const tiles = (page: Page) => page.getByRole("main").getByRole("button", { name: /created/ });

async function signInAs(page: Page, username: string) {
    await page.context().clearCookies();
    await page.goto(`${baseURL}/login`);
    await page.evaluate(() => localStorage.clear());
    await page.goto(`${baseURL}/login`);
    await fillLogin(page, username, PASSWORD);
    await expect(page).toHaveURL(/\/projects/, { timeout: 15_000 });
}

test("a user created for one project sees that project and no other", async ({ page }) => {
    const username = unique("ada");
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/users`);
    await page.getByRole("button", { name: "New user" }).click();
    await page.getByRole("radio", { name: "Set a password myself" }).click();
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Initial password").fill(PASSWORD);
    await expect(page.getByText("This user will see no project until you add one.")).toBeVisible();
    await page.getByRole("button", { name: "Add project" }).click();
    await choose(page, "Project", "Staging");
    await choose(page, "Role in the project", "Operator");
    await page.getByRole("button", { name: "Create" }).click();
    await confirmIdentity(page);
    await expect(page.getByRole("button", { name: `Projects of ${username}: Staging` })).toBeVisible();

    await signInAs(page, username);
    await page.goto(`${baseURL}/projects`);
    await expect(tiles(page)).toHaveText([/Staging/]);
    // Nor by its address.
    await page.goto(`${baseURL}/projects/default/hosts`);
    await expect(page.getByText("Project not found")).toBeVisible();
});

test("a project's admin adds a user by name; without a project one sees none", async ({ page }) => {
    const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
    const staging = (await listProjects(backendURL, token)).find((p) => p.slug === "staging")!;
    const [lead, bob] = [unique("lead"), unique("bob")];
    await postAsAdmin("/api/v1/users", { username: lead, password: PASSWORD, role: "viewer", projects: [{ project_id: staging.id, role: "admin" }] });
    await postAsAdmin("/api/v1/users", { username: bob, password: PASSWORD, role: "viewer" });

    await signInAs(page, bob);
    await page.goto(`${baseURL}/projects`);
    await expect(page.getByText("You have no projects yet")).toBeVisible();
    await expect(page.getByRole("main").getByText(bob)).toBeVisible();

    await signInAs(page, lead);
    await page.goto(`${baseURL}/projects/staging/settings/members`);
    await page.getByRole("button", { name: "Add member" }).click();
    await page.getByLabel("User name").fill("nobody-here");
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await confirmIdentity(page, PASSWORD); // for bob too
    await expect(page.getByText("No user was added. Check the name with a server admin.")).toBeVisible();
    await page.getByLabel("User name").fill(bob);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.getByRole("combobox", { name: `Role of ${bob}` })).toHaveText("Viewer");

    await signInAs(page, bob);
    await page.goto(`${baseURL}/projects`);
    await expect(tiles(page)).toHaveText([/Staging/]);
});
