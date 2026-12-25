import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeInspections } from "../fixtures/inspections";
import { expect, test } from "../fixtures/test";

// Inspections and their runs (#470).
const URL = "/projects/default/security/inspections";

test("from the list to what is new in the last run", async ({ page }) => {
    const { asked } = await fakeInspections(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/security");
    await page.getByRole("navigation", { name: "Security pages" }).getByRole("link", { name: "Inspections" }).click();
    await expect(page).toHaveURL(URL);
    const rows = page.getByTestId("inspections-table").locator("tbody tr");
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toContainText("Every day at 03:30 (Europe/Berlin)");
    await expect(rows.first()).toContainText("14 of 184 hosts failed");
    await expect(rows.nth(1)).toContainText("By hand only");

    await rows.first().getByRole("link", { name: "Production baseline" }).click();
    const runs = page.getByTestId("inspection-runs-table").locator("tbody tr");
    await expect(runs).toHaveCount(3);
    await expect(runs.nth(2)).toContainText("Given up");
    await runs.first().getByRole("link").first().click();

    // Opens on what did not pass.
    await expect(page).toHaveURL(/runs\/r3\?result=failed&result=warning&result=unknown$/);
    const results = page.getByTestId("inspection-results-table").locator("tbody tr");
    await expect(results).toHaveCount(5);
    await expect(page.getByText("Hosts that only that run had: db-old-01, db-old-02.")).toBeVisible();
    await page.getByTestId("inspection-checks-table").getByRole("link", { name: "2 newly failed" }).click();
    await expect(results).toHaveCount(1);
    expect(asked.at(-1)).toContain("check=ssh_logins&change=newly_failed");
    await results.first().getByRole("button", { name: "Details" }).click();
    await expect(page.getByText("And 5 more, which this run did not keep.")).toBeVisible();

    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export CSV" }).click();
    expect((await download).suggestedFilename()).toMatch(/^inspection-default-\d{4}-\d\d-\d\d\.csv$/);
    expect(asked.at(-1)).toContain("check=ssh_logins&change=newly_failed");
});

test("an admin adds, runs, changes and deletes one", async ({ page }) => {
    const { calls } = await fakeInspections(page, { none: true });
    await loginAsAdmin(page);
    await page.goto(URL);
    await expect(page.getByText("No inspections yet")).toBeVisible();
    await page.getByRole("button", { name: "Add inspection" }).click();
    const dialog = page.getByRole("dialog");
    // All but those that need something first.
    await expect(dialog.getByRole("checkbox", { name: "Changed programs" })).not.toBeChecked();
    await expect(dialog.getByRole("checkbox", { name: "Allowed ports" })).not.toBeChecked();
    await expect(dialog.getByRole("checkbox", { name: "Sudo" })).toBeChecked();
    await dialog.getByRole("checkbox", { name: "Allowed ports" }).click();
    await dialog.getByLabel("Allowed ports: ports").fill("22, 53/udp");
    await dialog.getByRole("combobox", { name: "Run it" }).click();
    await page.getByRole("option", { name: "Every week" }).click();
    await dialog.getByLabel("Time zone").click();
    await page.getByPlaceholder("Find a time zone").fill("berlin");
    await page.keyboard.press("Enter");
    await dialog.getByRole("button", { name: "Add inspection" }).click();
    await expect(dialog).toHaveCount(0);
    const added = JSON.parse(calls[0].slice(calls[0].indexOf("{")));
    expect(added.schedule).toEqual({ every: "week", weekday: "monday", at: "03:00", time_zone: "Europe/Berlin" });
    expect(added.checks).toHaveLength(14);
    expect(added.checks.at(-1)).toEqual({ check: "allowed_ports", max_age_hours: 48, ports: ["22", "53/udp"] });

    await page.getByRole("button", { name: "Edit Baseline" }).click();
    await expect(dialog.getByLabel("Allowed ports: ports")).toHaveValue("22, 53/udp");
    await dialog.getByRole("combobox", { name: "Run it" }).click();
    await page.getByRole("option", { name: "Only by hand" }).click();
    await expect(dialog.getByText("Its day and time are not kept")).toBeVisible();
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("By hand only")).toBeVisible();
    expect(calls[1]).toContain('"schedule":{}');

    await page.getByRole("button", { name: "Run Baseline now" }).click();
    await expect(page).toHaveURL(`${URL}/runs/r4`);
    await expect(page.getByText("Running, 100 hosts so far")).toBeVisible();
    await expect(page.getByRole("button", { name: "Export CSV" })).toHaveCount(0);

    await page.goto(URL);
    await expect(page.getByRole("button", { name: "Run Baseline now" })).toBeDisabled();
    await page.getByRole("button", { name: "Delete Baseline" }).click();
    await expect(page.getByRole("alertdialog")).toContainText("all of their results are deleted too");
    await page.getByRole("button", { name: "Delete inspection" }).click();
    await expect(page.getByText("No inspections yet")).toBeVisible();
});

test("a viewer reads and changes nothing", async ({ page }) => {
    await fakeInspections(page);
    await loginAsMember(page, "viewer");
    await page.goto(URL);
    await expect(page.getByTestId("inspections-table").locator("tbody tr")).toHaveCount(2);
    await expect(page.getByRole("button", { name: /Run|Edit|Delete|Add/ })).toHaveCount(0);
});

test("the server runs one and keeps its results", async ({ page }) => {
    const name = `e2e ${Date.now().toString(36)}`;
    await loginAsAdmin(page);
    await page.goto(URL);
    await page.getByRole("button", { name: "Add inspection" }).first().click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill(name);
    await dialog.getByRole("combobox", { name: "Run it" }).click();
    await page.getByRole("option", { name: "Every day" }).click();
    await dialog.getByRole("button", { name: "Add inspection" }).click();
    await expect(dialog).toHaveCount(0);

    await page.getByRole("button", { name: `Run ${name} now` }).click();
    await expect(page.getByRole("heading", { name })).toBeVisible();
    await expect(page.getByRole("button", { name: "Export CSV" })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText("There is no earlier run to compare with.")).toBeVisible();
    await expect(page.getByTestId("inspection-checks-table").locator("tbody tr")).toHaveCount(13);
    await expect(page.getByTestId("inspection-results-table").locator("tbody tr").first()).toBeVisible();

    await page.getByRole("link", { name: "All runs" }).click();
    await expect(page.getByText(/^Next: /)).toBeVisible();
    await expect(page.getByTestId("inspection-runs-table").locator("tbody tr")).toHaveCount(1);
    await page.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete inspection" }).click();
    await expect(page).toHaveURL(URL);
    await expect(page.getByText(name, { exact: true })).toHaveCount(0);
});
