import { shotPath } from "../fixtures/auth";
import { expect, test } from "../fixtures/inventory";

// Host Environment and History tabs (#479): populated and empty
// states, search, detail panes and "Collect now". Inventory data comes
// from fixtures/inventory.ts; everything else is the live stack.

test.describe("host Environment tab", () => {
    test("summary, search and process / file detail", async ({ page, inventory }) => {
        const tab = await inventory.open("environment");

        const summary = tab.getByTestId("env-snapshot-summary");
        await expect(summary).toContainText("complete");
        await expect(summary).toContainText("5 minutes ago");
        await expect(tab.getByRole("tab", { name: "Processes (5)" })).toBeVisible();
        await expect(tab.getByRole("tab", { name: "Files (3)" })).toBeVisible();
        await expect(tab.getByLabel("Collection status")).toContainText(
            "Last collected 5 minutes ago on connect",
        );

        // A process opens its detail beneath itself.
        const processes = tab.getByTestId("env-processes-table");
        const rows = processes.locator("tbody > tr").filter({ has: page.getByRole("button", { name: "Details" }) });
        const detail = processes.locator("[data-slot=table] [data-slot=table-container]");
        await expect(rows).toHaveCount(5);
        await expect(processes.getByText("5 processes")).toBeVisible();
        const gunicorn = rows.filter({ hasText: "gunicorn" }).first();
        await expect(gunicorn).toContainText("2087");
        await gunicorn.getByRole("button", { name: "Details" }).click();
        await expect(processes).toContainText("deploy (uid 1000, gid 1000)");
        await expect(detail.getByRole("row", { name: /SENTRY_RELEASE/ })).toContainText("shop@4.2.1");

        await summary.scrollIntoViewIfNeeded();
        await page.screenshot({ path: shotPath("24-host-environment.png") });

        // Search narrows the process list and the variables shown.
        const search = tab.getByRole("searchbox", { name: "Search names, commands, variables and values" });
        await search.fill("database_url");
        await expect(rows).toHaveCount(1);
        await expect(rows).toContainText("2087");
        await expect(detail.getByRole("row")).toHaveCount(2); // header + DATABASE_URL
        await search.fill("no-such-variable");
        await expect(tab.getByText("No processes match")).toBeVisible();
        await search.fill("");

        // Files mode lists the parsed environment and startup files.
        await tab.getByRole("tab", { name: "Files (3)" }).click();
        await expect(tab.getByRole("tab", { name: "Files (3)" })).toHaveAttribute("aria-selected", "true");
        const files = tab.getByTestId("env-files-table");
        const fileRows = files.locator("tbody > tr").filter({ has: page.getByRole("button", { name: "Details" }) });
        await expect(fileRows).toHaveCount(3);
        await fileRows.filter({ hasText: "/home/deploy/.profile" }).getByRole("button", { name: "Details" }).click();
        await expect(files.getByRole("row", { name: /^EDITOR/ })).toContainText("vim");
    });

    test("Collect now replaces the snapshot", async ({ page, inventory }) => {
        const tab = await inventory.open("environment");
        const summary = tab.getByTestId("env-snapshot-summary");
        await expect(tab.getByRole("tab", { name: "Processes (5)" })).toBeVisible();
        await expect(tab.getByRole("tab", { name: "Files (3)" })).toBeVisible();

        const refreshed = page.waitForResponse(
            (r) => r.request().method() === "POST" && r.url().endsWith("/env/refresh"),
        );
        await summary.getByRole("button", { name: "Collect now" }).click();
        await refreshed;

        await expect(page.getByText("Environment refreshed")).toBeVisible();
        await expect(tab.getByRole("tab", { name: "Processes (6)" })).toBeVisible();
        await expect(tab.getByRole("tab", { name: "Files (3)" })).toBeVisible();
        await expect(summary).toContainText("a few seconds ago");
        await expect(tab.getByTestId("env-processes-table").getByRole("cell", { name: "backup" }).first()).toBeVisible();
    });

    test("empty state collects on demand", async ({ page, inventory }) => {
        const tab = await inventory.open("environment", { environment: "empty" });

        await expect(tab.getByText("No environment snapshot yet")).toBeVisible();
        await expect(tab.getByLabel("Collection status")).toContainText("Not collected yet");
        await expect(tab.getByTestId("env-snapshot-summary")).toHaveCount(0);
        await page.screenshot({ path: shotPath("26-host-environment-empty.png") });

        await tab.getByRole("button", { name: "Collect now" }).click();
        await expect(tab.getByRole("tab", { name: "Processes (6)" })).toBeVisible();
        await expect(tab.getByRole("tab", { name: "Files (3)" })).toBeVisible();
        await expect(tab.getByText("No environment snapshot yet")).toHaveCount(0);
    });
});

test.describe("host History tab", () => {
    test("lists entries newest first and searches them", async ({ page, inventory }) => {
        const tab = await inventory.open("history");

        const table = tab.getByTestId("history-table");
        const rows = table.locator("tbody tr");
        await expect(tab.getByText("6 commands")).toBeVisible();
        await expect(rows).toHaveCount(6);
        await expect(rows.first()).toContainText("tail -n 50 /var/log/nginx/error.log");
        await expect(rows.first()).toContainText("3/2/2026, 11:06:40 AM");
        await expect(rows.last()).toContainText("git -C /srv/shop pull --ff-only");
        await expect(tab.getByLabel("Collection status")).toContainText(
            "Last collected 5 minutes ago on connect",
        );

        await page.screenshot({ path: shotPath("25-host-history.png") });

        // Search runs on the server (q=) and matches commands, paths and users.
        const search = tab.getByRole("searchbox", { name: "Search commands, paths or users" });
        await search.fill("systemctl");
        await expect(tab.getByText("1 command", { exact: true })).toBeVisible();
        await expect(rows).toHaveCount(1);
        await expect(rows.first()).toContainText("sudo systemctl restart shop");
        await search.fill(".zsh_history");
        await expect(rows).toHaveCount(3);
        await search.fill("no-such-command");
        await expect(tab.getByText("No commands match")).toBeVisible();
        await expect(rows).toHaveCount(0);
    });

    test("Collect now records new entries", async ({ page, inventory }) => {
        const tab = await inventory.open("history");
        await expect(tab.getByText("6 commands")).toBeVisible();

        await tab.getByRole("button", { name: "Collect now" }).click();
        await expect(page.getByText("Recorded 2 history entries")).toBeVisible();
        await expect(tab.getByText("8 commands")).toBeVisible();
        await expect(tab.getByTestId("history-table").locator("tbody tr").first()).toContainText(
            "du -sh /srv/shop/media",
        );
    });

    test("empty state", async ({ page, inventory }) => {
        const tab = await inventory.open("history", { history: "empty" });

        await expect(tab.getByText("No command history recorded yet")).toBeVisible();
        await expect(tab.getByLabel("Collection status")).toContainText("Not collected yet");
        await expect(tab.getByTestId("history-table").locator("table")).toHaveCount(0);
        await page.screenshot({ path: shotPath("27-host-history-empty.png") });
    });
});
