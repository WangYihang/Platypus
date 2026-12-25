import { loginAsAdmin } from "../fixtures/auth";
import { expectAccessible } from "../fixtures/axe";
import { expect, test } from "../fixtures/test";

// A display on a wall opens a link of its own and shows the project without
// a sign-in, until the link is removed (#676).
test("a display opens with its link, and is empty once the link is removed", async ({ page, browser }) => {
    await loginAsAdmin(page);
    await page.goto("/projects/default/settings/displays");
    await page.getByRole("button", { name: "Add display" }).click();
    await page.getByRole("textbox", { name: "Name", exact: true }).fill("Hall");
    await page.getByRole("button", { name: "Create link" }).click();
    const link = await page.getByText(/\/display#pdl_/).innerText();
    await page.getByRole("button", { name: /saved/i }).click();

    // The display has the page of the server itself, and nobody who is signed in.
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    const display = await context.newPage();
    await display.goto(link);
    await expect(display.getByText("online", { exact: true })).toBeVisible();
    await expectAccessible(display);
    expect(display.url()).not.toContain("pdl_");
    await display.reload();
    await expect(display.getByText("online", { exact: true })).toBeVisible();

    await page.getByRole("row", { name: /Hall/ }).getByRole("button", { name: "Remove" }).click();
    await page.getByRole("dialog").or(page.getByRole("alertdialog")).getByRole("button", { name: "Remove" }).click();
    await expect(display.getByText("This display no longer has access.")).toBeVisible({ timeout: 25_000 });
    await expect(display.getByText("online", { exact: true })).toHaveCount(0);
    await expectAccessible(display);
    await context.close();
});
