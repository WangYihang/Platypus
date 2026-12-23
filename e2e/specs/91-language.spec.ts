import { expect, test } from "../fixtures/test";
import { ADMIN_PASSWORD, ADMIN_USERNAME, backendURL, baseURL } from "../fixtures/env";

// The language of the web UI: the browser's on the first visit, and then
// the one the user chose. The other specs all run in English.

test.describe("in a Chinese browser", () => {
    test.use({ locale: "zh-CN" });

    test("the first visit is in Chinese, and the choice on the login page stays", async ({ page }) => {
        await page.goto(`${baseURL}/login`);
        await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
        const language = page.getByRole("combobox", { name: "语言" });
        await expect(language).toHaveText("简体中文");

        await language.click();
        await page.getByRole("option", { name: "English" }).click();
        await expect(page.getByRole("button", { name: "Log in", exact: true })).toBeVisible();
        await expect(page.locator("html")).toHaveAttribute("lang", "en");
        await page.reload();
        await expect(page.getByRole("button", { name: "Log in", exact: true })).toBeVisible();
    });

    test("the language can be changed in the preferences", async ({ page }) => {
        await page.goto(`${baseURL}/login`);
        await page.getByLabel("服务端地址", { exact: true }).fill(backendURL);
        await page.getByLabel("用户名", { exact: true }).fill(ADMIN_USERNAME);
        await page.getByLabel("密码", { exact: true }).fill(ADMIN_PASSWORD);
        await page.getByRole("button", { name: "登录", exact: true }).click();
        await expect(page).toHaveURL(/\/projects/);

        await page.goto(`${baseURL}/preferences`);
        await page.getByLabel("语言", { exact: true }).click();
        await page.getByRole("option", { name: "English" }).click();
        await expect(page.getByRole("heading", { name: "Preferences", level: 1 })).toBeVisible();
        await page.getByLabel("Language", { exact: true }).click();
        await page.getByRole("option", { name: "简体中文" }).click();
        await expect(page.getByLabel("语言", { exact: true })).toBeVisible();
    });
});

test("in an English browser the first visit loads no Chinese", async ({ page }) => {
    const chinese: string[] = [];
    page.on("request", (r) => {
        if (/zh-CN|zh-cn/.test(r.url())) chinese.push(r.url());
    });
    await page.goto(`${baseURL}/login`);
    await expect(page.getByRole("button", { name: "Log in", exact: true })).toBeVisible();
    await expect(page.locator("html")).toHaveAttribute("lang", "en");
    expect(chinese).toEqual([]);
});

test.describe("in a browser with neither", () => {
    test.use({ locale: "fr-FR" });

    test("the first visit is in English", async ({ page }) => {
        await page.goto(`${baseURL}/login`);
        await expect(page.getByRole("button", { name: "Log in", exact: true })).toBeVisible();
    });
});
