import type { Page } from "@playwright/test";

import { fillLogin, loginAsAdmin } from "../fixtures/auth";
import { ADMIN_PASSWORD, baseURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// To give somebody access takes the administrator's password again (#706), once
// for several people in a row; without it nothing changes.

const TEXTS = {
    en: {
        newUser: "New user", byPassword: "Set a password myself", username: "Username", initial: "Initial password", create: "Create",
        created: (u: string) => `Created ${u}`, reset: "Reset password", ofUser: (u: string) => `Reset the password of ${u}`, next: "New password", doReset: "Reset", done: "Password updated",
        why: "give somebody access. After this, the page does not ask again for 5 minutes.", mine: "Password of your account", confirm: "Confirm", cancel: "Cancel",
        wrong: "That is not the password of your account.",
    },
    "zh-CN": {
        newUser: "新建用户", byPassword: "自己设置密码", username: "用户名", initial: "初始密码", create: "创建",
        created: (u: string) => `已创建 ${u}`, reset: "重置密码", ofUser: (u: string) => `重置 ${u} 的密码`, next: "新密码", doReset: "重置", done: "密码已修改",
        why: "授予访问权限。确认后，在此页面中 5 分钟内不再询问。", mine: "你的账号密码", confirm: "确认", cancel: "取消",
        wrong: "你的账号密码不正确。",
    },
};

const question = (page: Page) => page.getByTestId("confirm-identity");

for (const [language, text] of Object.entries(TEXTS)) {
    test(`a new user and a new password take the password again, in ${language}`, async ({ page, browser }) => {
        const [ann, bob] = ["ann", "bob"].map((n) => `${n}-${language.toLowerCase()}-${Date.now().toString(36)}`) as [string, string];
        const fill = async (username: string) => {
            await page.getByRole("button", { name: text.newUser }).click();
            await page.getByRole("radio", { name: text.byPassword }).click();
            await page.getByLabel(text.username, { exact: true }).fill(username);
            await page.getByLabel(text.initial).fill("chosen for them");
            await page.getByRole("button", { name: text.create, exact: true }).click();
        };
        await loginAsAdmin(page);
        await page.evaluate((l) => localStorage.setItem("platypus.lang", l), language);
        await page.goto(`${baseURL}/admin/users`); // a new page has no answer yet

        await fill(ann);
        await expect(question(page)).toContainText(text.why);
        await question(page).getByLabel(text.mine).fill("not mine");
        await question(page).getByRole("button", { name: text.confirm }).click();
        await expect(question(page)).toContainText(text.wrong);
        await expect(page.getByText(text.created(ann))).toHaveCount(0);
        await question(page).getByLabel(text.mine).fill(ADMIN_PASSWORD);
        await question(page).getByRole("button", { name: text.confirm }).click();
        await expect(page.getByText(text.created(ann))).toBeVisible();

        // The next one is not asked for.
        await fill(bob);
        await expect(page.getByText(text.created(bob))).toBeVisible();

        await page.reload();
        const reset = async (password: string) => {
            await page.getByRole("row").filter({ hasText: ann }).getByRole("button", { name: text.reset }).click();
            const dialog = page.getByRole("dialog").filter({ hasText: text.ofUser(ann) });
            await dialog.getByRole("radio", { name: text.byPassword }).click();
            await dialog.getByLabel(text.next).fill(password);
            await dialog.getByRole("button", { name: text.doReset, exact: true }).click();
        };
        await reset("another one for ann");
        await question(page).getByLabel(text.mine).fill(ADMIN_PASSWORD);
        await question(page).getByRole("button", { name: text.confirm }).click();
        await expect(page.getByText(text.done)).toBeVisible();

        const other = await (await browser.newContext({ ignoreHTTPSErrors: true })).newPage();
        await other.goto(`${baseURL}/login`);
        await fillLogin(other, ann, "another one for ann");
        await expect(other).toHaveURL(/\/projects/);
        await other.context().close();
    });
}

test("who does not confirm changes nothing", async ({ page }) => {
    const text = TEXTS.en;
    await loginAsAdmin(page);
    await page.goto(`${baseURL}/admin/users`);
    await page.getByRole("button", { name: text.newUser }).click();
    await page.getByRole("radio", { name: text.byPassword }).click();
    await page.getByLabel(text.username, { exact: true }).fill("nobody-confirmed");
    await page.getByLabel(text.initial).fill("chosen for them");
    await page.getByRole("button", { name: text.create, exact: true }).click();
    await question(page).getByRole("button", { name: text.cancel }).click();
    await expect(page.getByText("Canceled: you did not confirm that it is you.")).toBeVisible();
    await page.reload();
    await expect(page.getByRole("button", { name: text.newUser })).toBeVisible();
    await expect(page.getByRole("row").filter({ hasText: "nobody-confirmed" })).toHaveCount(0);
});
