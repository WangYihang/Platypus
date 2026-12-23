import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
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

// The server has the titles in English only.
test("a finding of the live host is found by its Chinese title and by its English one", async ({ page }) => {
    const answer = page.waitForResponse(/\/security-findings/);
    await loginAsAdmin(page);
    await page.evaluate(() => localStorage.setItem("platypus.lang", "zh-CN"));
    await page.goto(`${baseURL}/projects/default/security`);
    const { findings } = (await (await answer).json()) as { findings: { title: string }[] };
    const chinese = await page.getByRole("row").nth(1).getByRole("cell").nth(2).innerText();
    expect(chinese).toMatch(/\p{Script=Han}/u);

    const search = page.getByPlaceholder("搜索标题或证据");
    const row = page.getByRole("row", { name: chinese });
    for (const text of [chinese, findings[0].title]) {
        await search.fill(text);
        await expect(page).toHaveURL((url) => url.searchParams.get("q") === text);
        await expect(row.first()).toBeVisible();
    }
    await search.fill("没有这样的问题");
    await expect(row).toHaveCount(0);
});

// The server sends its own sentences in English, with codes beside them.
test("rules of the server and what they would find are in Chinese", async ({ page }) => {
    await loginAsAdmin(page);
    await page.evaluate(() => localStorage.setItem("platypus.lang", "zh-CN"));
    await page.goto(`${baseURL}/projects/default/alerts/rules`);
    await expect(page.getByRole("switch", { name: "主机离线" })).toBeVisible();

    await page.getByRole("button", { name: "添加规则" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("combobox", { name: "监控内容" }).click();
    await page.getByRole("option", { name: "新的安全问题" }).click();
    await dialog.getByRole("combobox", { name: "最低严重程度" }).click();
    await page.getByRole("option", { name: /^低/ }).click();
    const answer = page.waitForResponse(/\/alert_rules\/preview/);
    await dialog.getByRole("button", { name: "用已有数据预览" }).click();
    const { examples } = (await (await answer).json()) as { examples: { title: string; hostname: string }[] };
    expect(examples.length).toBeGreaterThan(0);
    const found = dialog.getByTestId("alert-rule-preview").getByRole("listitem");
    await expect(found).toHaveCount(examples.length);
    for (const [i, { title }] of examples.entries()) {
        await expect(found.nth(i)).toContainText(/\p{Script=Han}/u);
        await expect(found.nth(i)).not.toContainText(title);
    }
});
