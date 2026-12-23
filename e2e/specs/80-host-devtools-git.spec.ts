import { allowClipboard, expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Developer tools (#452) and Repositories (#448) views.
const H = "/projects/default/hosts/host-web";

test("Developer tools lists every version and copies them", async ({ page, context, browserName }) => {
    await allowClipboard(context, browserName);
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/developer-tools`);
    const view = page.getByTestId("host-view-body-developer-tools");
    const rows = view.getByTestId("developer-tools-table").locator("tbody tr");
    await expect(rows).toHaveCount(9);
    await expect(rows.filter({ hasText: "/usr/local/bin/kubectl" })).toContainText("Unknown");
    await expect(rows.filter({ hasText: "3.13.1" })).toContainText("Default");
    await expect(rows.filter({ hasText: "3.11.9" })).not.toContainText("Default");
    // There are no checks, so nothing says they found nothing.
    await expect(view.getByRole("region", { name: "Findings" })).toHaveCount(0);

    await view.getByRole("button", { name: "Copy list" }).click();
    await expect(page.getByText("Copied the list")).toBeVisible();
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied.split("\n")).toHaveLength(9);
    expect(copied).toContain("Python 3.13.1 /home/ada/.pyenv/versions/3.13.1 (ada) default");

    await view.getByRole("button", { name: "Tool", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: /Python/ }).click();
    await page.keyboard.press("Escape");
    await expect(rows).toHaveCount(3);
    await expect(page).toHaveURL(/tool=python/);
    await rows.first().click();
    await expect(view).toContainText("python3.12-minimal 3.12.3-1ubuntu0.9");

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 9 versions", { exact: true })).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/developer-tools/refresh"]);
});

test("Repositories shows branch and remote, and leads from a finding to its rows", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(`${H}/repositories`);
    const view = page.getByTestId("host-view-body-repositories");
    const rows = view.getByTestId("repositories-table").locator("tbody tr");
    await expect(rows).toHaveCount(5);
    await expect(rows.first()).toContainText("feature/quotas");
    await expect(rows.first()).toContainText("In a rebase");
    await expect(rows.first()).toContainText("and 1 more");
    await expect(rows.last()).toContainText("9f3c1a7be2 (no branch)");
    await rows.first().click();
    await expect(view).toContainText("origin/feature/quotas, different at the last fetch");
    await expect(view).toContainText("active hooks, submodules");

    await view.getByRole("button", { name: /holds a credential/ }).click();
    await view.getByRole("button", { name: "Show the repositories" }).click();
    await expect(page).toHaveURL(/flags=credential_in_config/);
    await expect(rows).toHaveCount(1);
    await rows.first().click();
    await expect(view).toContainText("origin https://git.example.com/shop/web.git (a credential was left out)");

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText("Collected 5 repositories, 2 findings")).toBeVisible();
    expect(fleet.calls).toEqual(["POST /hosts/host-web/git-repositories/refresh"]);
});

test("a viewer reads both and collects neither", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    for (const [view, table] of [["developer-tools", "developer-tools-table"], ["repositories", "repositories-table"]]) {
        await page.goto(`${H}/${view}`);
        const body = page.getByTestId(`host-view-body-${view}`);
        await expect(body.getByTestId(table!).locator("tbody tr").first()).toBeVisible();
        await expect(body.getByRole("button", { name: "Collect now" })).toBeDisabled();
    }
});
