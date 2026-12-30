import { type AgentHandle, spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, postJSON } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { expectAccessible } from "../fixtures/axe";
import { backendURL } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Hosts that only let themselves be looked at (#710).

test.describe("on a real host", () => {
    let agent: AgentHandle | undefined;
    test.afterEach(() => agent?.kill());

    test("it is marked, offers nothing that its agent refuses, and a refusal is one sentence", async ({ page }) => {
        test.slow();
        const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
        const slug = `look-${Date.now().toString(36)}`;
        const project = await createProject(backendURL, token, "Look only", slug);
        agent = await spawnAgent({ projectID: project.id, labelForLogs: "look-only", lookOnly: true });
        const [host] = await listProjectHosts(backendURL, token, project.id);
        await loginAsAdmin(page);
        await page.goto(`/projects/${slug}/hosts`);
        const row = page.getByRole("row").filter({ hasText: host!.hostname! });
        await expect(row.getByText("Look only", { exact: true })).toBeVisible();

        const at = `/projects/${slug}/hosts/${host!.id}`;
        await page.goto(at);
        await expect(page.getByTestId("look-only-note")).toBeVisible();
        await expect(page.getByRole("button", { name: "Open terminal" })).toHaveCount(0);
        await expect(page.getByTestId("host-view-files")).toHaveCount(0);
        await expectAccessible(page);
        await page.getByTestId("look-only-mark").click();
        const dialog = page.getByTestId("look-only-dialog");
        await expect(dialog).toContainText("platypus-agent look-only off");
        await expectAccessible(page);

        // An old link says why there is nothing.
        await page.goto(`${at}/files`);
        await expect(page.getByTestId("refused-view")).toContainText("Files is not available on this host");
        await expectAccessible(page);

        // What looks still answers.
        await page.goto(`${at}/processes`);
        await expect(page.getByRole("table").getByRole("row").nth(1)).toBeVisible({ timeout: 45_000 });

        // Another client asks for a command all the same: the server leaves the host out.
        const task = await postJSON<{ id: string }>(
            `${backendURL}/api/v1/projects/${project.id}/agents/bulk/exec`,
            { agent_ids: [host!.agent_id], command: "id", async: true },
            token,
        );
        await page.goto(`/projects/${slug}/activity/tasks/${task.id}`);
        const results = page.getByTestId("task-hosts-table");
        await expect(results).toContainText("Look only: nothing runs there.");
        await expect(page.getByText("host_look_only")).toHaveCount(0);
    });
});

test("a command for several hosts leaves look-only ones out, and says how many", async ({ page }) => {
    await fakeFleet(page, { more: 2, lookOnly: ["host-web", "host-ad"] });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    for (const name of ["web-fra-01", "ad-ams-01", "node-002"]) await page.getByRole("checkbox", { name: `Select ${name}` }).click();
    await page.getByTestId("selection-bar").getByRole("button", { name: "Run command…" }).click();
    const dialog = page.getByTestId("bulk-exec-dialog");
    await expect(dialog.getByTestId("bulk-target-counts")).toHaveText("1 of 3 hosts selected · 2 look only");
    await expect(dialog.getByRole("checkbox", { name: "Include web-fra-01" })).toBeDisabled();
    await expect(dialog.getByText("look only, left out")).toHaveCount(2);
    await expectAccessible(page);
});

test("a look-only Windows host says what is not available yet", async ({ page }) => {
    await fakeFleet(page, { lookOnly: ["host-ad"] });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/services");
    await expect(page.getByTestId("refused-view")).toContainText("This page is not available yet on a look-only Windows host.");
    await expectAccessible(page);
});

test("the switch adds the option to the install command, and says what follows", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts?enroll=1");
    await page.locator('[data-testid^="enroll-wizard-preset-pick-"]').first().click();
    await page.getByTestId("enroll-wizard-generate").click();
    const run = page.getByTestId("enroll-wizard-run");
    await expect(run.getByText(/^sh -c /)).toBeVisible();
    await run.getByRole("switch", { name: "Look only" }).click();
    await expect(run.getByText(/^env PLATYPUS_LOOK_ONLY=1 sh -c /)).toBeVisible();
    const warning = run.getByTestId("look-only-warning");
    await expect(warning).toContainText("They may contain passwords, tokens and other secrets.");
    await expectAccessible(page);
    await warning.getByRole("button", { name: "What is allowed" }).click();
    await expect(page.getByTestId("look-only-rules")).toContainText("Open terminals and remote desktops");
    await expectAccessible(page);
    await page.keyboard.press("Escape");
    // Closing it leaves the command, which is shown only once.
    await expect(run.getByText(/^env PLATYPUS_LOOK_ONLY=1 sh -c /)).toBeVisible();
});
