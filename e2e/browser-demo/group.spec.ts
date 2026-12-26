// The Chinese world: docs/design/browser-demo.md.

import { loaded } from "../fixtures/loaded";
import { command, expect, test } from "./site";

test("starts the collection of the second line", async ({ page, demo }) => {
    await demo.open("plant/hosts/host-line-02/info", "zh");
    await expect(page.locator("#main")).toContainText("二号线自");
    await page.getByRole("link", { name: "服务", exact: true }).click();
    await page.getByPlaceholder("搜索名称").fill("LineCollector");
    const service = page.getByRole("row", { name: /二号线数据采集服务/ });
    await expect(service).toContainText("已停止");
    await page.getByRole("button", { name: "打开终端", exact: true }).click();
    const screen = page.locator(".xterm-rows");
    await expect(screen).toContainText("PS C:\\");
    await command(page, "Start-Service LineCollector");
    await expect(service).toContainText("运行中");
});

test("offers the next story when one is solved", async ({ page, demo }) => {
    await demo.open("plant/hosts/host-files-01/usage", "zh");
    const bar = page.getByTestId("demo-bar");
    await expect(bar).toContainText("files-01 的磁盘空间不足");
    await page.getByRole("button", { name: "打开终端", exact: true }).click();
    await expect(page.locator(".xterm-rows")).toContainText("root@files-01:~#");
    await command(page, "rm -r /srv/backup/old");
    await bar.getByRole("link", { name: /二号线/ }).click();
    await expect(page.getByRole("heading", { name: "line-02" })).toBeVisible();
});

test("another language is another world, after a question", async ({ page, demo }) => {
    await demo.open("/preferences", "zh");
    const choose = async () => {
        await page.getByRole("combobox", { name: /语言/ }).click();
        await page.getByRole("option", { name: "English" }).click();
    };
    await choose();
    await page.getByRole("alertdialog").getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByRole("heading", { name: "偏好设置" })).toBeVisible();
    await choose();
    await page.getByRole("alertdialog").getByRole("button", { name: "Start again" }).click();
    await expect(page.getByRole("heading", { name: "Office" })).toBeVisible();
});

test("a person of one project is not in the others", async ({ page, demo }) => {
    await demo.open("plant/settings/members", "zh");
    await expect(page.getByRole("row", { name: /zhaolx/ })).toBeVisible();
    await demo.open("centre/settings/members", "zh");
    await expect(page.getByRole("row", { name: /zhoum/ })).toBeVisible();
    await expect(page.getByRole("row", { name: /zhaolx/ })).toHaveCount(0);
});

test("says so when something is not part of the demo", async ({ page, demo }) => {
    await demo.open("centre/settings/members", "zh");
    await page.getByRole("row", { name: /liwj/ }).getByRole("button").last().click();
    await page.getByRole("alertdialog").getByRole("button").last().click();
    await expect(page.getByText("演示不包含此功能。").first()).toBeVisible();
    // It is noted, which is right here.
    await page.evaluate(() => Object.assign(window, { unanswered: [] }));
});

test("fits a phone", async ({ page, demo }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await demo.open("plant/hosts/host-files-01/info", "zh");
    await expect(page.getByRole("heading", { name: "files-01" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

const PAGES = [
    ...["centre", "plant", "commerce"].flatMap((p) => ["overview", "hosts", "alerts/list", "alerts/rules", "alerts/mutes", "activity/events", "activity/scripts", "activity/scripts/script-1", "security", "inventory/problems", "inventory/backups", "inventory/machines", "settings/port-forwarding", "settings/displays"].map((v) => `${p}/${v}`)),
    ...["oa-01/services", "fin-db-01/hardware", "backup-01/disk-space", "jump-01/logins", "ad-01/services"].map((v) => `centre/hosts/host-${v}`),
    ...["mes-01/package-audit", "files-01/backups", "line-02/logs", "qc-01/security", "gw-xc/info"].map((v) => `plant/hosts/host-${v}`),
    ...["web-02/containers", "web-02/package-audit", "db-01/usage", "edge-01/network-security", "mac-design/processes"].map((v) => `commerce/hosts/host-${v}`),
];
for (const at of PAGES) {
    test(`has data for ${at}`, async ({ page, demo }) => {
        await demo.open(at, "zh");
        await expect(page.locator("#main")).not.toBeEmpty();
        await loaded(page);
        await expect(page.locator("#main")).not.toContainText("正在加载");
        await expect(page.getByText("演示不包含此功能")).toHaveCount(0);
    });
}
