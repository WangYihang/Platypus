import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { fakeTasks } from "../fixtures/tasks";
import { expect, test } from "../fixtures/test";

// All places of the server for readings are taken, so one waits as a task
// (#703). The server is made up: a real one has 500 places.
const HARDWARE = "/projects/default/hosts/host-web/hardware";
const TASKS = "/projects/default/activity/tasks";

async function fullServer(page: Page) {
    await fakeFleet(page);
    await fakeTasks(page, { waits: true });
    const since = Math.floor(Date.now() / 1000);
    let waits = false;
    await page.route(/\/hosts\/host-web\/hardware\/refresh$/, (route) => {
        waits = true;
        return route.fulfill({ status: 202, json: { reading: { read: "hardware", reading_since_unix: since, waiting_task_id: "task-waits" } } });
    });
    await page.route(/\/hosts\/host-web\/inventory\/status$/, (route) =>
        route.fulfill({
            json: {
                host_id: "host-web", online: true, policy_mode: "full", schedule_interval_seconds: 86_400, reads: [], actions: [],
                kinds: [{
                    kind: "hardware", auto_collect: true, interval_seconds: 86_400, next_run_unix: since + 3600, consecutive_failures: 0,
                    last_attempt_unix: since - 7200, last_success_unix: since - 7200,
                    ...(waits && { reading_since_unix: since, waiting_task_id: "task-waits" }),
                }],
            },
        }),
    );
    await page.route(/\/bulk_tasks\/task-waits\/cancel$/, (route) => {
        waits = false;
        return route.fallback();
    });
}

test("a refresh waits for the server, and the page of the host cancels it", async ({ page }) => {
    await fullServer(page);
    await loginAsAdmin(page);
    await page.goto(HARDWARE);
    const view = page.getByTestId("host-view-body-hardware");
    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(view.getByText(/^Waiting since .*the server is busy/)).toBeVisible();
    await expect(view.getByRole("button", { name: "Collect now" })).toBeDisabled();
    await view.getByRole("button", { name: "Cancel" }).click();
    await expect(view.getByText(/^Waiting since/)).toBeHidden();
    await expect(view.getByRole("button", { name: "Collect now" })).toBeEnabled();

    await page.goto(TASKS);
    await expect(page.getByTestId("tasks-table").locator("tbody tr").first()).toContainText("Cancelled");
});

test("the list of tasks says that it waits, and its page why and cancels it", async ({ page }) => {
    await fullServer(page);
    await loginAsAdmin(page);
    await page.goto(TASKS);
    const row = page.getByTestId("tasks-table").locator("tbody tr").first();
    await expect(row).toContainText("Collect: Hardware");
    await expect(row).toContainText("Waiting");
    await expect(page.getByTestId("running-tasks")).toHaveAccessibleName("1 task waiting");
    await row.getByRole("link", { name: "Collect: Hardware" }).click();
    await expect(page.getByTestId("task-hosts-table")).toContainText("The server is busy with other hosts. This starts by itself.");
    await page.getByRole("button", { name: "Stop task…" }).click();
    const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"));
    await expect(dialog).toContainText("It has not started");
    await dialog.getByRole("button", { name: "Stop task" }).click();
    await expect(page.getByTestId("task-hosts-table")).toContainText("Cancelled before it started.");
});
