import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Network view: which process, service and container is behind each
// listening port (#447).
test("Network says who listens, and leads to the service and the container", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-web/network");
    const view = page.getByTestId("host-view-body-network");
    const rows = view.getByTestId("listeners-table").locator("tbody tr");

    await expect(rows).toHaveCount(9);
    await expect(rows.nth(3)).toContainText("80");
    await expect(rows.nth(3)).toContainText("nginx 1204");
    await expect(rows.nth(6)).toContainText("Login session");
    await expect(rows.nth(7)).toContainText("UDP client");
    await expect(rows.nth(8)).toContainText("Not found");

    await rows.nth(3).getByText("All addresses").click();
    await expect(view.getByText("8 more processes have this port open.")).toBeVisible();
    await rows.nth(3).getByText("All addresses").click();

    await view.getByRole("button", { name: "Reachable on", exact: true }).first().click();
    await page.getByRole("menuitemcheckbox", { name: "All addresses" }).click();
    await page.keyboard.press("Escape");
    await expect(rows).toHaveCount(7);
    await view.getByRole("button", { name: "Clear all" }).click();

    await view.getByPlaceholder(/^Search port/).fill("shop-db");
    await expect(rows).toHaveCount(1);
    await expect(rows.getByRole("link", { name: "docker.service" })).toHaveAttribute("href", /\/host-web\/services\?q=docker\.service$/);
    await rows.getByRole("link", { name: "shop-db" }).click();
    await expect(page).toHaveURL(/\/host-web\/containers\?q=shop-db$/);
});
