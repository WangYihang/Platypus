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
        await expect(summary).toContainText("5 processes · 3 files");
        await expect(tab.getByLabel("Collection status")).toContainText(
            "Last collected 5 minutes ago on connect",
        );

        // The first process is selected; picking another shows its detail.
        const processes = tab.getByTestId("env-process-list");
        const detail = tab.getByTestId("env-process-detail");
        await expect(processes.getByRole("button")).toHaveCount(5);
        await expect(detail).toContainText("Process 1");
        await processes.getByRole("button", { name: /gunicorn/ }).click();
        await expect(detail).toContainText("Process 2087");
        await expect(detail).toContainText("deploy (uid 1000, gid 1000)");
        await expect(detail.getByRole("row", { name: /SENTRY_RELEASE/ })).toContainText("shop@4.2.1");

        await summary.scrollIntoViewIfNeeded();
        await page.screenshot({ path: shotPath("24-host-environment.png") });

        // Search narrows the process list and the variables shown.
        const search = tab.getByRole("searchbox", { name: "Search environment" });
        await search.fill("database_url");
        await expect(processes.getByRole("button")).toHaveCount(1);
        await expect(detail).toContainText("Process 2087");
        await expect(detail.getByRole("row")).toHaveCount(2); // header + DATABASE_URL
        await search.fill("no-such-variable");
        await expect(processes).toContainText("No processes match the search.");
        await search.fill("");

        // Files mode lists the parsed environment and startup files.
        await tab.getByRole("button", { name: "Files (3)" }).click();
        await expect(tab.getByRole("button", { name: "Files (3)" })).toHaveAttribute("aria-pressed", "true");
        const files = tab.getByTestId("env-file-list");
        const fileDetail = tab.getByTestId("env-file-detail");
        await expect(files.getByRole("button")).toHaveCount(3);
        await files.getByRole("button", { name: /\/home\/deploy\/\.profile/ }).click();
        await expect(fileDetail).toContainText("/home/deploy/.profile");
        await expect(fileDetail.getByRole("row", { name: /EDITOR/ })).toContainText("vim");
    });

    test("Collect now replaces the snapshot", async ({ page, inventory }) => {
        const tab = await inventory.open("environment");
        const summary = tab.getByTestId("env-snapshot-summary");
        await expect(summary).toContainText("5 processes · 3 files");

        const refreshed = page.waitForResponse(
            (r) => r.request().method() === "POST" && r.url().endsWith("/env/refresh"),
        );
        await summary.getByRole("button", { name: "Collect now" }).click();
        await refreshed;

        await expect(page.getByText("Environment refreshed")).toBeVisible();
        await expect(summary).toContainText("6 processes · 3 files");
        await expect(summary).toContainText("a few seconds ago");
        await expect(tab.getByTestId("env-process-list").getByRole("button", { name: /backup/ })).toBeVisible();
    });

    test("empty state collects on demand", async ({ page, inventory }) => {
        const tab = await inventory.open("environment", { environment: "empty" });

        await expect(tab.getByText("No environment snapshot yet")).toBeVisible();
        await expect(tab.getByLabel("Collection status")).toContainText("Not collected yet");
        await expect(tab.getByTestId("env-snapshot-summary")).toHaveCount(0);
        await page.screenshot({ path: shotPath("26-host-environment-empty.png") });

        await tab.getByRole("button", { name: "Collect now" }).click();
        await expect(tab.getByTestId("env-snapshot-summary")).toContainText("6 processes · 3 files");
        await expect(tab.getByText("No environment snapshot yet")).toHaveCount(0);
    });
});

test.describe("host History tab", () => {
    test("lists entries newest first and searches them", async ({ page, inventory }) => {
        const tab = await inventory.open("history");

        const table = tab.getByTestId("history-table");
        const rows = table.locator("tbody tr");
        await expect(tab.getByTestId("history-total")).toHaveText("6 recorded");
        await expect(rows).toHaveCount(6);
        await expect(rows.first()).toContainText("tail -n 50 /var/log/nginx/error.log");
        await expect(rows.first()).toContainText("3/2/2026, 11:06:40 AM");
        await expect(rows.last()).toContainText("git -C /srv/shop pull --ff-only");
        await expect(tab.getByLabel("Collection status")).toContainText(
            "Last collected 5 minutes ago on connect",
        );

        await page.screenshot({ path: shotPath("25-host-history.png") });

        // Search runs on the server (q=) and matches commands, paths and users.
        const search = tab.getByRole("searchbox", { name: "Search command history" });
        await search.fill("systemctl");
        await expect(tab.getByTestId("history-total")).toHaveText("1 recorded");
        await expect(rows).toHaveCount(1);
        await expect(rows.first()).toContainText("sudo systemctl restart shop");
        await search.fill(".zsh_history");
        await expect(rows).toHaveCount(3);
        await search.fill("no-such-command");
        await expect(tab.getByText("No matching history entries")).toBeVisible();
        await expect(table).toHaveCount(0);
    });

    test("Collect now records new entries", async ({ page, inventory }) => {
        const tab = await inventory.open("history");
        await expect(tab.getByTestId("history-total")).toHaveText("6 recorded");

        await tab.getByRole("button", { name: "Collect now" }).click();
        await expect(page.getByText("Recorded 2 history entries")).toBeVisible();
        await expect(tab.getByTestId("history-total")).toHaveText("8 recorded");
        await expect(tab.getByTestId("history-table").locator("tbody tr").first()).toContainText(
            "du -sh /srv/shop/media",
        );
    });

    test("empty state", async ({ page, inventory }) => {
        const tab = await inventory.open("history", { history: "empty" });

        await expect(tab.getByText("No command history recorded yet")).toBeVisible();
        await expect(tab.getByTestId("history-total")).toHaveText("0 recorded");
        await expect(tab.getByLabel("Collection status")).toContainText("Not collected yet");
        await expect(tab.getByTestId("history-table")).toHaveCount(0);
        await page.screenshot({ path: shotPath("27-host-history-empty.png") });
    });
});
