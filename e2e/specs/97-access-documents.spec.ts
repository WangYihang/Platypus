import type { Page } from "@playwright/test";

import { confirmIdentity, loginAsAdmin } from "../fixtures/auth";
import { ADMIN_PASSWORD, ADMIN_USERNAME, backendURL } from "../fixtures/env";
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
    await confirmIdentity(page);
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

test("a link that fills in the form, opened before signing in", async ({ page, context }) => {
    await page.goto("/account/tokens/new");
    await page.getByLabel("Name", { exact: true }).fill("watch");
    await page.getByRole("radio", { name: "Monitoring" }).click();
    await page.getByRole("radio", { name: "Every project" }).click();
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.getByRole("button", { name: "Copy a link to this form" }).click();
    const link = new URL(await page.evaluate(() => navigator.clipboard.readText()));
    expect(link.origin).toBe(backendURL);

    await page.evaluate(() => localStorage.removeItem("platypus.sessions"));
    // A new document, as from a mail: only the part after # differs otherwise.
    await page.goto("about:blank");
    await page.goto(link.pathname + link.hash);
    await expect(page).toHaveURL(/\/login/);
    await page.getByLabel("Username", { exact: true }).fill(ADMIN_USERNAME);
    await page.getByLabel("Password", { exact: true }).fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(page.getByText("A link filled in this form")).toBeVisible();
    await expect(page.getByLabel("Name", { exact: true })).toHaveValue("watch");
    await expect(page.getByRole("radio", { name: "Monitoring" })).toBeChecked();
    await expect(page.getByRole("radio", { name: "Every project" })).not.toBeChecked();
    await expect(page.getByText("Still missing: the projects.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Issue token" })).toBeDisabled();
});

test("a token for some addresses works only from there", async ({ page, request }) => {
    await page.goto("/account/tokens/new");
    await page.getByLabel("Name", { exact: true }).fill("office");
    await page.getByRole("radio", { name: "Read only" }).click();
    await page.getByRole("radio", { name: "Every project" }).click();
    await page.getByRole("radio", { name: "Only from these addresses" }).click();
    await expect(page.getByText("Still missing: the addresses.")).toBeVisible();
    const list = page.getByLabel("Addresses and ranges, one per line");
    await list.fill("203.0.113.7/24");
    await expect(page.getByText(/Did you mean 203\.0\.113\.0\/24/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Issue token" })).toBeDisabled();
    await expect(page.getByText("Works from any address")).toHaveCount(0);
    await list.fill("203.0.113.0/24");
    await expect(page.getByText("Works only from 203.0.113.0/24")).toBeVisible();
    await page.getByRole("button", { name: "Issue token" }).click();
    await confirmIdentity(page);
    const token = (await page.getByText(/^pat_\w+\.\w+$/).textContent())!;
    await page.getByRole("button", { name: /saved/i }).click();

    const read = () => request.get(`${backendURL}/api/v1/projects`, { headers: { Authorization: `Bearer ${token}` } });
    const refused = await read();
    expect(refused.status()).toBe(403);
    expect(((await refused.json()) as { error: string }).error).toContain("127.0.0.1");

    // One more address, for which the answer above still counts.
    await page.getByRole("link", { name: "Edit office" }).click();
    await page.getByRole("button", { name: "Add 127.0.0.1" }).click();
    await expect(page.getByText("From 127.0.0.1")).toBeVisible();
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("row", { name: /office/ })).toContainText("only from 127.0.0.1, 203.0.113.0/24");
    expect((await read()).status()).toBe(200);
});

test("two tokens take the password once, and another page asks again", async ({ page }) => {
    const issue = async (name: string) => {
        await page.getByRole("link", { name: "Issue token" }).click();
        await page.getByLabel("Name", { exact: true }).fill(name);
        await page.getByRole("radio", { name: "Read only" }).click();
        await page.getByRole("radio", { name: "Every project" }).click();
        await page.getByRole("button", { name: "Issue token" }).click();
    };
    const saved = page.getByRole("button", { name: /saved/i });
    await page.goto("/account/tokens");
    await issue("first");
    await confirmIdentity(page);
    await saved.click();
    await issue("second");
    await saved.click();
    await expect(page.getByRole("row", { name: /second/ })).toBeVisible();

    await page.reload();
    await issue("third");
    await expect(page.getByTestId("confirm-identity")).toBeVisible();
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByText("Canceled: you did not confirm that it is you.")).toBeVisible();
    await expect(page.getByLabel("Name", { exact: true })).toHaveValue("third");
});

test("a form with changes asks before it is left, also with Back", async ({ page }) => {
    await page.goto("/account/tokens");
    await page.getByRole("link", { name: "Issue token" }).click();
    await page.getByLabel("Name", { exact: true }).fill("half done");
    const question = page.getByRole("alertdialog", { name: "Discard unsaved text?" });
    await page.goBack();
    await expect(question).toBeVisible();
    await question.getByRole("button", { name: "Keep editing" }).click();
    await expect(page.getByLabel("Name", { exact: true })).toHaveValue("half done");
    await page.goBack();
    await question.getByRole("button", { name: "Discard" }).click();
    await expect(page).toHaveURL(/\/account\/tokens$/);
});

test("the page of a token says what it used and what it lacked", async ({ page, request }) => {
    await page.goto("/account/tokens/new");
    await page.getByLabel("Name", { exact: true }).fill("measured");
    await page.getByRole("radio", { name: "Every project" }).click();
    await page.getByRole("radiogroup", { name: "Hosts", exact: true }).getByRole("radio", { name: "View" }).click();
    await page.getByRole("radiogroup", { name: "Projects", exact: true }).getByRole("radio", { name: "View" }).click();
    await page.getByRole("button", { name: "Issue token" }).click();
    await confirmIdentity(page);
    const secret = (await page.getByText(/^pat_/).textContent())!;
    await page.getByRole("button", { name: /saved/i }).click();
    const headers = { Authorization: `Bearer ${secret}` };
    expect((await request.get(`${backendURL}/api/v1/users`, { headers })).status()).toBe(403);
    const projects = (await (await request.get(`${backendURL}/api/v1/projects`, { headers })).json()) as { projects: { id: string }[] };
    expect((await request.get(`${backendURL}/api/v1/projects/${projects.projects[0].id}/hosts`, { headers })).status()).toBe(200);

    await page.getByRole("link", { name: "Edit measured" }).click();
    const uses = page.getByRole("list", { name: "What it uses" });
    await expect(uses.getByRole("listitem").filter({ hasText: "admin:users" })).toContainText("Refused once");
    await expect(uses.getByRole("listitem").filter({ hasText: "hosts:read" })).toContainText("Used");
    await expect(uses.getByRole("listitem").filter({ hasText: "projects:read" })).toBeVisible();
});

test("a token gets a new secret, and the old one is ended", async ({ page, request }) => {
    await page.goto("/account/tokens/new");
    await page.getByLabel("Name", { exact: true }).fill("renewed");
    await page.getByRole("radio", { name: "Every project" }).click();
    await page.getByRole("radiogroup", { name: "Hosts", exact: true }).getByRole("radio", { name: "View" }).click();
    await page.getByRole("button", { name: "Issue token" }).click();
    await confirmIdentity(page);
    const secret = async () => {
        const text = (await page.getByText(/^pat_/).textContent())!;
        await page.getByRole("button", { name: /saved/i }).click();
        return text;
    };
    const status = async (token: string) =>
        (await request.get(`${backendURL}/api/v1/projects`, { headers: { Authorization: `Bearer ${token}` } })).status();
    const first = await secret();
    await page.getByRole("link", { name: "Edit renewed" }).click();
    await page.getByRole("button", { name: "New secret" }).click();
    await page.getByRole("radio", { name: "Another end" }).click();
    await page.getByLabel("Valid for (days)").fill("5");
    await page.getByRole("alertdialog").getByRole("button", { name: "New secret" }).click();
    const second = await secret();
    expect(second).not.toBe(first);
    await expect(page.getByText(/This token ends/)).toBeVisible();
    expect([await status(first), await status(second)]).toEqual([200, 200]);

    await page.getByRole("button", { name: "End the old secret" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "End the old secret" }).click();
    await expect(page.getByText("The old secret works too")).toBeHidden();
    expect([await status(first), await status(second)]).toEqual([401, 200]);
});
