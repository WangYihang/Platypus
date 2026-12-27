import type { Page } from "@playwright/test";

import { type AgentHandle, spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts, waitForCommands } from "../fixtures/api";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { fakeFleet } from "../fixtures/fleet";
import { fakeTasks } from "../fixtures/tasks";
import { allowClipboard, expect, test } from "../fixtures/test";

// Bulk tasks (#533): the dialogs start one, its page follows it and the list
// keeps it. The first part runs commands on a real agent; every agent of a
// test machine is the same host, so tasks with many hosts are made up.

const TASKS = "/projects/default/activity/tasks";
const hostRows = (page: Page) =>
    page.getByTestId("task-hosts-table").locator("tbody tr:not([data-testid$='-skeleton'])");
const counts = (page: Page) => page.getByTestId("task-progress").getByTestId("task-counts");

test.describe("on a real host", () => {
    let agent: AgentHandle;
    let slug: string;
    let host: string;
    let hostID: string;
    let projectID: string;

    test.beforeEach(async ({ page }) => {
        const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
        slug = `tasks-${Date.now().toString(36)}`;
        const project = await createProject(backendURL, token, slug, slug);
        agent = await spawnAgent({ projectID: project.id, labelForLogs: "tasks" });
        await expect
            .poll(async () => (await listProjectHosts(backendURL, token, project.id))[0]?.online, { timeout: 15_000 })
            .toBe(true);
        const [found] = await listProjectHosts(backendURL, token, project.id);
        host = found!.hostname!;
        [hostID, projectID] = [found!.id, project.id];
        await waitForCommands(backendURL, token, project.id, found!.id);
        await loginAsAdmin(page);
        await page.goto(`/projects/${slug}/hosts`);
    });
    test.afterEach(() => agent.kill());

    // run starts a command from the selection bar and ends on its task.
    async function run(page: Page, line: string) {
        await page.getByRole("checkbox", { name: `Select ${host}` }).click();
        await page.getByTestId("selection-bar").getByRole("button", { name: "Run command…" }).click();
        const dialog = page.getByTestId("bulk-exec-dialog");
        await dialog.getByLabel("Command").fill(line);
        await dialog.getByRole("button", { name: "Run on 1 host" }).click();
        await expect(page).toHaveURL(/\/activity\/tasks\/[^/]+$/);
        await expect(page.getByRole("heading", { level: 1, name: line })).toBeVisible();
    }

    test("a command succeeds, fails, is found again and finds its host offline", async ({ page }) => {
        await run(page, "echo all good");
        await expect(counts(page)).toHaveText(`${host}: Succeeded`);
        await expect(hostRows(page)).toContainText("all good");

        await page.goto(`/projects/${slug}/hosts`);
        const line = "echo half done; echo no space left >&2; exit 3";
        await run(page, line);
        await expect(counts(page)).toHaveText(`${host}: Failed`);
        await expect(hostRows(page)).toContainText("no space left");
        await hostRows(page).getByRole("link", { name: host }).click();
        const result = page.getByTestId("host-result");
        await expect(result).toContainText("It ended with exit code 3.");
        await expect(result.getByRole("region", { name: "stdout" })).toContainText("half done");
        await expect(result.getByRole("region", { name: "stderr" })).toContainText("no space left");

        // Leave, and come back through the navigation.
        await page.goto(`/projects/${slug}/overview`);
        await page.getByRole("link", { name: "Activity", exact: true }).click();
        await page.getByRole("link", { name: "Tasks", exact: true }).click();
        const list = page.getByTestId("tasks-table");
        await expect(list.locator("tbody tr")).toHaveCount(2);
        await expect(list.locator("tbody tr").first()).toContainText(`${host}: Failed`);
        await list.getByRole("link", { name: line }).click();
        await expect(counts(page)).toHaveText(`${host}: Failed`);

        // The host goes away: a retry is a new task that says so.
        await agent.kill();
        await expect(async () => {
            await page.getByRole("button", { name: "Retry…" }).click();
            await page.getByTestId("retry-dialog").getByRole("button", { name: "Retry on 1 host" }).click();
            await expect(counts(page)).toHaveText(`${host}: Offline`, { timeout: 5000 });
        }).toPass({ timeout: 30_000 });
        await expect(hostRows(page)).toContainText("The agent was not connected. Nothing was sent.");
        await page.getByRole("link", { name: "Retry of an earlier task" }).click();
        await expect(page.getByRole("heading", { level: 1, name: line })).toBeVisible();
    });

    test("a running command outlives the page, and an agent that dies leaves it unknown", async ({ page }) => {
        await run(page, "sleep 50");
        await expect(counts(page)).toHaveText(`${host}: Running`);
        const url = page.url();
        // Another page: the status bar says that something runs, and leads back.
        await page.goto(`/projects/${slug}/overview`);
        const running = page.getByTestId("running-tasks");
        await expect(running).toHaveAccessibleName(`1 task running on ${host}`);
        await running.click();
        await expect(page).toHaveURL(url);

        process.kill(agent.pid, "SIGKILL");
        await expect(counts(page)).toHaveText(`${host}: Unknown`, { timeout: 20_000 });
        await expect(hostRows(page)).toContainText("The connection broke before the answer. The command may have run.");
        await expect(page.getByText("Nobody knows how it ended on 1 host")).toBeVisible();
        await expect(running).toHaveCount(0);

        await page.getByRole("button", { name: "Retry…" }).click();
        const dialog = page.getByTestId("retry-dialog");
        await expect(dialog.getByRole("checkbox", { name: /unknown outcome/ })).not.toBeChecked();
        await expect(dialog).toContainText("can run it a second time");
        await expect(dialog.getByRole("button", { name: "Retry on 0 hosts" })).toBeDisabled();
    });

    test("a scan is a task with the name of its host, and its result is on the page of the host", async ({ page }) => {
        const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
        await waitForCommands(backendURL, token, projectID, hostID, "sys-security");
        const post = await fetch(`${backendURL}/api/v1/projects/${projectID}/hosts/${hostID}/security-scan`, {
            method: "POST",
            headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
            body: "{}",
        });
        expect(post.status).toBe(202);
        await page.goto(`/projects/${slug}/activity/tasks`);
        const row = page.getByTestId("tasks-table").getByRole("row").filter({ hasText: "Security scan" });
        await expect(row).toContainText(host);
        await row.getByRole("link").first().click();
        await expect(page.getByRole("heading", { level: 1, name: "Security scan" })).toBeVisible();
        await expect(counts(page)).toHaveText(`${host}: Succeeded`, { timeout: 60_000 });
        // Without the agent, which stops with the test, this would be a 404.
        const checks = page.waitForResponse(/\/security-checks/);
        await hostRows(page).getByRole("link").first().click();
        await expect(page).toHaveURL(new RegExp(`/hosts/${hostID}/security$`));
        expect((await checks).status()).toBe(200);
    });
});

test.describe("on many hosts", () => {
    test("filters the hosts by outcome and copies them", async ({ page, context, browserName }) => {
        await allowClipboard(context, browserName);
        await fakeTasks(page);
        await loginAsAdmin(page);
        await page.goto(`${TASKS}/task-command`);
        await expect(counts(page)).toHaveText("2 succeeded2 failed1 unknown2 offline");
        await page.getByRole("button", { name: "Copy failed hosts" }).click();
        await expect(page.getByText("Copied 2 host names")).toBeVisible();
        expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("web-ams-01\ndb-fra-01");

        await page.getByRole("button", { name: "Status" }).click();
        await page.getByRole("menuitemcheckbox", { name: /Offline/ }).click();
        await page.keyboard.press("Escape");
        await expect(hostRows(page)).toHaveCount(2);
        await expect(page).toHaveURL(`${TASKS}/task-command?state=offline`);
        await page.reload();
        await expect(hostRows(page)).toHaveCount(2);
    });

    test("cancels what has not started, then retries it", async ({ page }) => {
        const { retries } = await fakeTasks(page);
        await loginAsAdmin(page);
        await page.goto(`${TASKS}/task-upgrade`);
        await expect(hostRows(page).filter({ hasText: "web-ams-01" })).toContainText("Download, 48%");
        await page.getByRole("button", { name: "Stop task…" }).click();
        const ask = page.getByRole("alertdialog");
        await expect(ask).toContainText("This stops the hosts that have not started");
        await expect(ask).toContainText("What is running cannot be stopped");
        await ask.getByRole("button", { name: "Stop task" }).click();
        await expect(ask).toBeHidden();
        await expect(counts(page)).toContainText("2 cancelled");
        await expect(counts(page)).toContainText("2 running");
        await expect(page.getByRole("button", { name: "Stop task…" })).toHaveCount(0);

        await page.goto(`${TASKS}/task-command`);
        await page.getByRole("button", { name: "Retry…" }).click();
        const dialog = page.getByTestId("retry-dialog");
        const go = dialog.getByRole("button", { name: "Retry on 4 hosts" });
        await expect(go).toBeDisabled();
        await dialog.getByLabel(/to confirm/).fill("4");
        await go.click();
        await expect(page).toHaveURL(`${TASKS}/task-command-retry`);
        expect(retries).toEqual([{ states: ["failed:!needs_approval", "offline"] }]);
    });

    test("approves one scope change at a time", async ({ page }) => {
        const { retries } = await fakeTasks(page);
        await loginAsAdmin(page);
        await page.goto(`${TASKS}/task-plugin`);
        // They did not fail, and can be told from those that did.
        await expect(counts(page)).toHaveText("1 succeeded3 need approval");
        await expect(page.getByRole("button", { name: "Copy failed hosts" })).toHaveCount(0);
        await page.getByRole("button", { name: "Status" }).click();
        await page.getByRole("menuitemcheckbox", { name: /Needs approval/ }).click();
        await page.keyboard.press("Escape");
        await expect(page).toHaveURL(`${TASKS}/task-plugin?state=needs_approval`);
        await expect(page.getByTestId("host-state")).toHaveText(["Needs approval", "Needs approval", "Needs approval"]);
        const groups = page.getByTestId("scope-approval-groups");
        await expect(groups).toContainText("2 hosts: web-fra-02, web-ams-01");
        await expect(groups).toContainText("1 host: db-fra-01");
        await expect(page.getByRole("button", { name: "Retry…" })).toHaveCount(0);
        const first = groups.getByTestId("scope-approval-group-3f2a9c1d5e7b");
        const go = first.getByRole("button", { name: "Approve and upgrade 2 hosts" });
        await expect(go).toBeDisabled();
        await first.getByTestId("scope-approval-check").click();
        await go.click();
        await expect(page).toHaveURL(`${TASKS}/task-plugin-retry`);
        expect(retries).toEqual([{ states: ["failed:needs_approval"], confirm_scope_change: true, scope_digest: "3f2a9c1d5e7b8a6f" }]);
    });

    test("fits a phone", async ({ page }) => {
        await page.setViewportSize({ width: 390, height: 844 });
        await fakeTasks(page);
        await loginAsAdmin(page);
        await page.goto(TASKS);
        const items = page.getByTestId("tasks-table").getByRole("listitem").filter({ has: page.getByRole("link") });
        await expect(items).toHaveCount(4);
        const width = () => page.evaluate(() => document.documentElement.scrollWidth);
        expect(await width()).toBeLessThanOrEqual(390);
        await items.nth(1).getByRole("link").click();
        const rows = page.getByTestId("task-hosts-table").getByRole("listitem").filter({ has: page.getByRole("link") });
        await expect(rows).toHaveCount(7);
        expect(await width()).toBeLessThanOrEqual(390);
        // A long line of output leaves the state in view.
        const row = rows.filter({ hasText: "web-ams-01" });
        await row.scrollIntoViewIfNeeded();
        await expect(row.getByTestId("host-state")).toBeInViewport({ ratio: 1 });
        await row.getByRole("link").click();
        await expect(page.getByTestId("host-result")).toContainText("the first 16 KiB of 89");
        expect(await width()).toBeLessThanOrEqual(390);
    });
});

test("an SSH key is added on two hosts, and removed also where it was the last way in", async ({ page }) => {
    const KEY = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDXqV5bPpP0mBYJ0e8rG4mT1hUoWc7nQx2sKf9LdZaE3 ada@laptop";
    await fakeFleet(page);
    const { keyChanges } = await fakeTasks(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    for (const host of ["web-fra-01", "cache-fra-01"]) await page.getByRole("checkbox", { name: `Select ${host}` }).click();
    await page.getByTestId("selection-bar").getByRole("button", { name: "Add SSH keys…" }).click();
    const add = page.getByTestId("bulk-add-key-dialog");
    await add.getByLabel("Public keys").fill(KEY);
    await add.getByLabel("User").fill("ada");
    await add.getByLabel(/to confirm/).fill("2");
    await add.getByRole("button", { name: "Add on 2 hosts" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Add SSH key: ada@laptop" })).toBeVisible();
    await expect(counts(page)).toHaveText("2 succeeded");
    expect(keyChanges[0]).toMatchObject({ user: "ada", keys: [KEY], agent_ids: { length: 2 } });

    // The inventory knows the key on one host; the other Linux hosts are looked at too.
    await page.goto("/projects/default/inventory?kind=ssh-keys");
    await page.getByTestId("ssh-key-matches-table").locator("tbody tr", { hasText: "ada@laptop" }).getByRole("checkbox").click();
    await page.getByRole("button", { name: "Remove keys…" }).click();
    const remove = page.getByTestId("remove-keys-dialog");
    await expect(remove.getByRole("checkbox", { name: /Also look on the \d+ other Linux/ })).toBeChecked();
    const go = remove.getByRole("button", { name: /^Remove from \d+ hosts$/ });
    await expect(go).toBeDisabled();
    const n = (await go.textContent())!.match(/\d+/)![0];
    await remove.getByLabel(/to confirm/).fill(n);
    await go.click();
    await expect(page.getByRole("heading", { level: 1, name: "Remove SSH key: ada@laptop" })).toBeVisible();
    await expect(page.getByText("1 host needs your approval")).toBeVisible();
    expect(keyChanges[1]!.agent_ids).toHaveLength(Number(n));

    await page.getByRole("button", { name: "Remove there too…" }).click();
    await page.getByRole("button", { name: "Remove on 1 host" }).click();
    await expect(counts(page)).toHaveText("web-fra-01: Succeeded");
    const { agent_ids, fingerprints } = keyChanges[1]!;
    expect(keyChanges[2]).toEqual({ agent_ids: agent_ids.slice(0, 1), fingerprints, last_way_in: true });
});

test("a file goes to two hosts, and the old one comes back where it was replaced", async ({ page }) => {
    await fakeFleet(page);
    const { sent } = await fakeTasks(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    for (const host of ["web-fra-01", "cache-fra-01"]) await page.getByRole("checkbox", { name: `Select ${host}` }).click();
    await page.getByTestId("selection-bar").getByRole("button", { name: "Send file…" }).click();
    const send = page.getByTestId("bulk-send-file-dialog");
    await send.getByLabel("Path on the hosts").fill("/etc/nginx/");
    await send.getByLabel("File", { exact: true }).setInputFiles({ name: "nginx.conf", mimeType: "text/plain", buffer: Buffer.from("user www;\n") });
    await expect(send.getByLabel("Path on the hosts")).toHaveValue("/etc/nginx/nginx.conf");
    await send.getByLabel(/to confirm/).fill("2");
    await send.getByRole("button", { name: "Send to 2 hosts" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Send nginx.conf to /etc/nginx/nginx.conf" })).toBeVisible();
    await expect(counts(page)).toHaveText("2 succeeded");
    expect(sent).toMatchObject([{ held: "user www;\n" }, { file_id: "held-1", name: "nginx.conf", path: "/etc/nginx/nginx.conf", agent_ids: { length: 2 } }]);
    await expect(page.getByText("Replaced · Old file: .platypus/nginx.conf.20261224-1200~")).toBeVisible();
    await expect(page.getByText("Already the same, not changed")).toBeVisible();

    await page.getByRole("button", { name: "Restore old file…" }).click();
    await page.getByRole("button", { name: "Restore on 1 host" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Restore /etc/nginx/nginx.conf" })).toBeVisible();
});

test.describe("roles", () => {
    test("a viewer is offered no bulk action, and of the tasks only the reports", async ({ page }) => {
        await fakeFleet(page);
        await loginAsMember(page, "viewer");
        await page.goto("/projects/default/hosts?tag=env%3Dprod");
        await expect(page.getByTestId("hosts-table").getByRole("link").first()).toBeVisible();
        await expect(page.getByTestId("bulk-actions")).toHaveCount(0);
        // Opening and comparing hosts only reads.
        await page.getByRole("checkbox", { name: "Select web-fra-01" }).click();
        await expect(page.getByTestId("selection-bar").getByRole("button")).toHaveText(["Open", "Compare", "Clear"]);
        await page.goto("/projects/default/activity/events");
        await page.getByRole("link", { name: "Tasks", exact: true }).click();
        await expect(page).toHaveURL(/activity\/tasks/);
        // The server lists no command of an admin to them.
        const kinds = page.getByTestId("tasks-table");
        await expect(kinds).toBeVisible();
        await expect(kinds.getByText("Command", { exact: true })).toHaveCount(0);
    });

    test("an operator runs commands and is offered no other change", async ({ page }) => {
        await fakeFleet(page);
        await loginAsMember(page, "operator");
        await page.goto("/projects/default/hosts");
        await page.getByRole("checkbox", { name: "Select web-fra-01" }).click();
        const bar = page.getByTestId("selection-bar");
        await expect(bar.getByRole("button", { name: "Run command…" })).toBeVisible();
        await expect(bar.getByRole("button", { name: "Add SSH keys…" })).toBeVisible();
        await expect(bar.getByRole("button", { name: "Send file…" })).toBeVisible();
        await expect(bar.getByRole("button", { name: /Upgrade|Install plugin|Tag/ })).toHaveCount(0);
        await page.goto(TASKS);
        await expect(page.getByTestId("tasks-table").or(page.getByText("No tasks yet")).first()).toBeVisible();
    });
});
