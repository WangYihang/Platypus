import { expect, test } from "../fixtures/test";
import { listProjects, postJSON } from "../fixtures/api";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { BASELINE_AGENT_ID, backendURL } from "../fixtures/env";

test.describe("audit logs", () => {
    // Full coverage (exec command → activity row appears) needs the
    // terminal RPC path, which currently blocks on v2 not creating
    // session rows (see 11-host-terminal for the detail). We still
    // validate that the page routes cleanly and the header renders,
    // so a regression in either layer is caught early.
    //
    // 2026-05 IA pass: the consolidated "Audit" entry split back
    // out into a top-level "Activity" tab whose default sub-tab is
    // "sessions" (live + closed). Activities / Recordings /
    // Transfers are sibling sub-tabs at /activity/events,
    // /activity/recordings, /activity/transfers.
    test("Activity route defaults to Sessions tab", async ({ page }) => {
        await loginAsAdmin(page);
        await page.getByRole("button", { name: /Default .*created/i }).click();
        await page.getByRole("link", { name: /^Activity$/ }).click();
        await expect(page).toHaveURL(/\/projects\/default\/activity\/sessions$/);
        await expect(page.getByRole("link", { name: /^Activity$/ })).toBeVisible();
    });

    test("Events name who acted, and filter by that name", async ({ page }) => {
        await loginAsAdmin(page);
        await page.goto("/projects/default/activity/events?scope=all&actor=admin");
        const rows = page.getByTestId("events-table").locator("tbody > tr").filter({ has: page.getByRole("button", { name: "Details" }) });
        await expect(rows.first()).toBeVisible();
        await expect(rows.filter({ hasNot: page.getByRole("cell", { name: "admin", exact: true }) })).toHaveCount(0);
    });

    // Only the end of the command, which the log shortens, has the word.
    test("A long command is complete for operators only, also in the search", async ({ page }) => {
        const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;
        const project = (await listProjects(backendURL, token)).find((p) => p.slug === "default")!;
        const word = `w${Date.now().toString(36)}`;
        const script = `echo "a script that is longer than what the log shows to everyone"; echo ${word}`;
        await postJSON(`${backendURL}/api/v1/projects/${project.id}/agents/${BASELINE_AGENT_ID}/exec`, { command: "sh", args: ["-c", script] }, token);
        const events = page.getByTestId("events-table");

        await loginAsMember(page, "operator");
        await page.goto(`/projects/default/activity/events?q=${word}`);
        await events.getByRole("button", { name: "Details" }).click();
        await expect(page.getByRole("region", { name: "Command" })).toContainText(`sh -c '${script}'`);

        await page.evaluate(() => localStorage.clear());
        await loginAsMember(page, "viewer");
        await page.goto(`/projects/default/activity/events?q=${word}`);
        await expect(page.getByText("No events match")).toBeVisible();
        await page.goto("/projects/default/activity/events?q=command.exec");
        await events.getByRole("button", { name: "Details" }).first().click();
        const command = page.getByRole("region", { name: "Command" });
        await expect(command).toContainText("you need the permission inventory:history");
        await expect(page.getByText(word)).toHaveCount(0);
    });
});
