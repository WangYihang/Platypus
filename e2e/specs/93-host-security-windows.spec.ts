import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The security checks of a Windows host, on the page that Linux has. The
// answers are fixtures; the plugin itself is tested in its own crate and in
// internal/agent/plugin.

test.use({ viewport: { width: 1440, height: 900 } });

async function open(page: import("@playwright/test").Page) {
    await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts/host-ad/security");
    return page.getByTestId("host-view-body-security");
}

test("a Windows host shows its findings and the check that could not run", async ({ page }) => {
    const view = await open(page);
    await expect(view).toContainText("high 1", { ignoreCase: true });
    await view.getByText("windows.administrators", { exact: true }).first().click();
    await expect(view).toContainText("Nearly everybody is an administrator");
    await expect(view).toContainText("Domain Users (S-1-5-21-9-9-9-513)");
    // Not read is not passed.
    await view.getByText("windows.defender", { exact: true }).first().click();
    await expect(view).toContainText("Defender is not running.");
});

test("the findings are in Chinese for who reads Chinese", async ({ page }) => {
    const view = await open(page);
    await page.evaluate(() => localStorage.setItem("platypus.lang", "zh-CN"));
    await page.reload();
    await view.getByText("windows.administrators", { exact: true }).first().click();
    await expect(view).toContainText("几乎所有人都是管理员");
    await expect(view).toContainText("Remove-LocalGroupMember -SID S-1-5-32-544");
});
