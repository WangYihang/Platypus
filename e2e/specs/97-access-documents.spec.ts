import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// Roles and tokens, as a form and as JSON, against the real server.

test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
});

/** Puts text into the JSON editor, in place of what is there. */
async function write(page: Page, text: string) {
    await page.getByRole("textbox", { name: "The document as JSON" }).fill(text);
}

test("a token for one project, made in the form and moved to another", async ({ page, request }) => {
    await page.goto("/account/tokens");
    await page.getByRole("link", { name: "Issue token" }).click();
    const create = page.getByRole("button", { name: "Issue token" });
    await expect(page.getByText("Still missing: the name, the projects and what it can do.")).toBeVisible();
    await expect(create).toBeDisabled();
    await page.getByLabel("Name", { exact: true }).fill("deploy");
    await page.getByRole("radio", { name: "Only chosen projects" }).click();
    await page.getByRole("checkbox", { name: "Staging" }).click();
    await page.getByRole("radiogroup", { name: "Projects", exact: true }).getByRole("radio", { name: "View" }).click();
    await create.click();
    const secret = (await page.getByText(/^pat_/).textContent())!;
    await page.getByRole("button", { name: "I saved it" }).or(page.getByRole("button", { name: /saved/i })).click();

    const slugs = async () => {
        const answer = await request.get(`${backendURL}/api/v1/projects`, { headers: { Authorization: `Bearer ${secret}` } });
        return ((await answer.json()) as { projects: { slug: string }[] }).projects.map((p) => p.slug);
    };
    expect(await slugs()).toEqual(["staging"]);

    await page.getByRole("link", { name: "Edit deploy" }).click();
    await page.getByRole("checkbox", { name: "Default" }).click();
    await page.getByRole("checkbox", { name: "Staging" }).click();
    await expect(page.getByText("Project Default")).toBeVisible();
    await expect(page.getByText("Project Staging")).toBeVisible();
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("row", { name: /deploy/ })).toContainText("default");
    expect(await slugs()).toEqual(["default"]);
});

test("a role pasted as JSON, with its mistakes in their lines", async ({ page }) => {
    await page.goto("/admin/access-control/new-role");
    await page.getByRole("tab", { name: "JSON" }).click();
    const role = { version: 1, kind: "role", slug: "e2e-deployer", name: "Deployer", is_project: true, permissions: ["files:*", "hosts:raed"] };
    await write(page, JSON.stringify(role, null, 2));
    const note = page.locator(".cm-access-note");
    await expect(note).toHaveText("There is no permission hosts:raed. Did you mean hosts:read?");
    const create = page.getByRole("button", { name: "Create role" });
    await expect(create).toBeDisabled();
    await page.getByRole("tab", { name: "Form" }).click();
    await expect(note).toBeVisible();

    await write(page, JSON.stringify({ ...role, permissions: ["files:*", "hosts:read"] }, null, 2));
    await expect(note).toHaveCount(0);
    await page.getByRole("tab", { name: "Form" }).click();
    await expect(page.getByRole("radiogroup", { name: "Files" }).getByRole("radio", { name: "Change" })).toBeChecked();
    await create.click();

    await page.getByRole("link", { name: "Deployer" }).click();
    await page.getByRole("radiogroup", { name: "Files" }).getByRole("radio", { name: "View" }).click();
    await expect(page.getByRole("listitem").filter({ hasText: "files:delete" }).getByLabel("Removed")).toBeVisible();
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("Role updated")).toBeVisible();
});
