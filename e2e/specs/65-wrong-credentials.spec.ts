import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { ADMIN_PASSWORD, backendURL } from "../fixtures/env";

// A wrong password or secret typed into a form is that field's error,
// not a lost session (#531).
test("a wrong current password keeps the session and is said inline", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/account");
    await page.getByRole("tab", { name: "Sign-in" }).click();
    await page.getByLabel("Current password").fill("not-my-password");
    await page.getByLabel("New password", { exact: true }).fill("new-password-1");
    await page.getByLabel("Confirm new password").fill("new-password-1");
    await page.getByRole("button", { name: "Update password" }).click();
    await expect(page.getByText("Current password is wrong")).toBeVisible();

    // Still signed in, with the old password.
    await page.goto("/projects");
    await expect(page).toHaveURL(/\/projects$/);
    await expect(page.getByTestId("shell-content-frame")).toBeVisible();
});

test("a wrong server secret is said inline", async ({ page }) => {
    // The live server already has an admin; show the first-admin step anyway.
    await page.route(/\/api\/v1\/auth\/info$/, (route) =>
        route.fulfill({ json: { product: "platypus", admin_bootstrapped: false } }),
    );
    await page.route(/\/api\/v1\/auth\/bootstrap$/, (route) =>
        route.fulfill({ status: 401, json: { error: "invalid secret" } }),
    );
    await page.goto("/onboarding");
    await page.getByTestId("onboarding-get-started").click();
    await page.getByTestId("onboarding-url").fill(backendURL);
    await page.getByTestId("onboarding-probe").click();
    await page.getByTestId("onboarding-secret").fill("nope");
    await page.locator('input[type="password"]').nth(1).fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Create admin" }).click();
    await expect(page.getByRole("alert").getByText("Wrong server secret")).toBeVisible();
    await expect(page.getByText(/session expired/i)).toHaveCount(0);
});
