import type { Page } from "@playwright/test";

import { fakeAlerts } from "../fixtures/alerts";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// Alerts and their rules (#467).
const URL = "/projects/default/alerts";
const rows = (page: Page) => page.getByTestId("alerts-table").locator("tbody tr");
const tab = (page: Page) => page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: /^Alerts/ });

test("the tab opens on open alerts; one is read, then acknowledged", async ({ page }) => {
    await fakeFleet(page);
    const { calls } = await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto("/projects/default/overview");
    await expect(tab(page).getByRole("img", { name: "3 open alerts" })).toBeVisible();
    await expect(page.getByTestId("attention-alerts")).toContainText("1 critical and 2 high.");
    await tab(page).click();
    await expect(page).toHaveURL(`${URL}/list?state=open`);
    await expect(rows(page)).toHaveCount(3);

    await rows(page).nth(1).getByRole("button", { name: "Details" }).click();
    await expect(page.getByText("By password at 2026-12-22 05:11 UTC.")).toBeVisible();
    await expect(page.getByRole("link", { name: "Open the host’s Logins" })).toHaveAttribute("href", /host-web\/logins$/);
    await rows(page).first().getByRole("button", { name: "Acknowledge" }).click();
    await expect(page.getByText("Acknowledged 1 alert")).toBeVisible();
    await expect(tab(page).getByRole("img", { name: "2 open alerts" })).toBeVisible();
    await expect(rows(page)).toHaveCount(2);

    await page.getByRole("checkbox", { name: "Select all loaded rows" }).click();
    await page.getByTestId("selection-bar").getByRole("button", { name: "Acknowledge" }).click();
    await expect(page.getByText("No open alerts")).toBeVisible();
    await expect(tab(page).getByRole("img")).toHaveCount(0);
    expect(calls).toEqual(['POST /alerts/acknowledge {"ids":["a1"]}', 'POST /alerts/acknowledge {"ids":["a2","a3"]}']);

    await page.getByRole("button", { name: "Show past alerts" }).click();
    await expect(rows(page)).toHaveCount(5);
    await expect(page).toHaveURL(`${URL}/list`);
});

test("whoever takes an alert is in place of its state, also on a phone", async ({ page }) => {
    await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto(`${URL}/list?state=open`);
    await rows(page).first().getByRole("button", { name: "Take" }).click();
    await expect(rows(page).first()).toContainText("admin is on it");
    await expect(rows(page).first().getByRole("button", { name: "Take" })).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByTestId("alerts-table").getByText("admin is on it")).toBeVisible();
});

test("a rule turned off asks first, one turned on does not", async ({ page }) => {
    const { calls } = await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await expect(page.getByText("Logins, the SSH audit, network security and hardware are collected every hour")).toBeVisible();
    await expect(page.getByText(/only a baseline/)).toBeVisible();
    await page.getByRole("switch", { name: "Host offline" }).click();
    await expect(page.getByRole("switch", { name: "Host offline" })).toBeChecked();
    await page.getByRole("switch", { name: "New SSH key" }).click();
    await expect(page.getByRole("alertdialog")).toContainText("Its open alerts are resolved");
    expect(calls).toEqual(['PATCH /alert_rules/rule-host_offline {"enabled":true}']);
    await page.getByRole("button", { name: "Turn off" }).click();
    await expect(page.getByRole("switch", { name: "New SSH key" })).not.toBeChecked();
});

test("an admin previews, adds, edits and deletes a rule", async ({ page }) => {
    await fakeFleet(page);
    const { calls } = await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await page.getByRole("button", { name: "Add rule" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("combobox", { name: "Watch for" }).click();
    await page.getByRole("option", { name: "Login after failed attempts" }).click();
    await dialog.getByLabel("Name").fill("Break-ins on production");
    await dialog.getByLabel("Failed logins, at least").fill("5");
    await dialog.getByLabel("Only hosts with the tag").fill("env=prod");
    await dialog.getByRole("button", { name: "Preview on stored data" }).click();
    await expect(dialog.getByTestId("alert-rule-preview")).toContainText("23 alerts in the last 7 days on 21 hosts");
    await expect(dialog.getByTestId("alert-rule-preview")).toContainText("only 121 of 184 hosts were checked in full");
    await expect(dialog.getByTestId("alert-rule-preview")).toContainText("and 3 more");
    // It is of the old limit once that changes.
    await dialog.getByLabel("Failed logins, at least").fill("6");
    await expect(dialog.getByTestId("alert-rule-preview")).toHaveCount(0);
    await dialog.getByRole("checkbox", { name: "On-call channel" }).click();
    await dialog.getByRole("button", { name: "Add rule" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText("failed 6 times or more")).toBeVisible();

    await page.getByRole("button", { name: "Edit Host offline" }).click();
    await dialog.getByLabel("Not seen for minutes").fill("5");
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText("A host has not been seen for 5 minutes.")).toBeVisible();

    await page.getByRole("button", { name: "Edit New on a host" }).click();
    for (const item of ["Autostart entry", "Container", "Port"]) await dialog.getByRole("checkbox", { name: item }).click();
    await expect(dialog.getByRole("button", { name: "Save" })).toBeDisabled();
    await dialog.getByRole("checkbox", { name: "Program" }).click();
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText("A collection finds a new program on a host.")).toBeVisible();

    await expect(page.getByRole("button", { name: /^Delete/ })).toHaveCount(1);
    await page.getByRole("button", { name: "Delete Break-ins on production" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete rule" }).click();
    await expect(page.getByRole("switch")).toHaveCount(14);
    expect(calls.filter((c) => !c.includes("preview"))).toEqual([
        'POST /alert_rules {"name":"Break-ins on production","params":{"failures":6,"window_min":60},"scope":{"tag":"env=prod"},"channel_ids":["w1"],"severity":"critical","kind":"login_after_failures","enabled":true}',
        'PATCH /alert_rules/rule-host_offline {"name":"Host offline","params":{"offline_min":5},"scope":{},"channel_ids":[],"severity":"medium"}',
        'PATCH /alert_rules/rule-item_new {"name":"New on a host","params":{"items":["program"]},"scope":{},"channel_ids":[],"severity":"medium"}',
        "DELETE /alert_rules/rule-own null",
    ]);
});

test("the real server previews, adds and deletes a rule", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await page.getByRole("button", { name: "Add rule" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("Quiet hosts");
    await dialog.getByRole("button", { name: "Preview on stored data" }).click();
    await expect(dialog.getByTestId("alert-rule-preview")).toContainText("offline that long now");
    await dialog.getByLabel("Only hosts with the tag").fill("env=none");
    await dialog.getByRole("button", { name: "Add rule" }).click();
    await expect(page.getByRole("switch", { name: "Quiet hosts" })).toBeChecked();
    await page.getByRole("button", { name: "Delete Quiet hosts" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete rule" }).click();
    await expect(page.getByRole("switch")).toHaveCount(17);
});

test("channels: a failed message is seen and sent again; one is added, tested and turned off", async ({ page }) => {
    await fakeFleet(page);
    const { calls } = await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto(`${URL}/list`);
    await expect(page.getByText("Messages to 1 channel do not arrive")).toBeVisible();
    await rows(page).first().getByRole("button", { name: "Details" }).click();
    const sent = page.getByRole("list", { name: "Sent to channels" });
    await expect(sent).toContainText("Alert to On-call channel");
    await expect(sent).toContainText("the receiver answered HTTP 503 (8 attempts)");
    await sent.getByRole("button", { name: "Send again" }).click();
    await expect(sent.getByText("pending")).toBeVisible();

    await page.getByRole("link", { name: "Open channels" }).click();
    await expect(page.getByTestId("alert-channels-table")).toContainText("the receiver answered HTTP 503");
    await page.getByTestId("alert-channels-table").getByRole("button", { name: "Details" }).first().click();
    const messages = page.getByRole("list", { name: "Messages" });
    await expect(messages.getByRole("listitem")).toHaveCount(4);
    await messages.getByRole("listitem").filter({ hasText: "2 hosts offline" }).getByRole("button", { name: "Send again" }).click();
    await expect(page.getByText("It is sent again within seconds").last()).toBeVisible();

    await page.getByRole("button", { name: "Add channel" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("Pager");
    await dialog.getByLabel("URL").fill("https://pager.example/token");
    await dialog.getByRole("checkbox", { name: "Tell when a host goes online or offline" }).click();
    await dialog.getByRole("button", { name: "Add channel" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId("alert-channels-table")).toContainText("pager.example");
    await page.getByRole("button", { name: "Send test to Pager" }).click();
    await expect(page.getByText("“Pager” took the test message")).toBeVisible();
    await page.getByRole("button", { name: "Send test to Ticket system" }).click();
    await expect(page.getByText("The test message did not arrive: the receiver answered HTTP 503")).toBeVisible();
    await page.getByRole("switch", { name: "Pager" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Turn off" }).click();
    await expect(page.getByRole("switch", { name: "Pager" })).not.toBeChecked();
    expect(calls).toEqual(expect.arrayContaining(["POST /alert_deliveries/d2/retry {}", "POST /alert_deliveries/m2/retry {}"]));
});

test("the real server keeps the URL of a channel to itself", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${URL}/channels`);
    await expect(page.getByText("No channels")).toBeVisible();
    await page.getByRole("button", { name: "Add channel" }).first().click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill("Pager");
    // A documentation name: it does not resolve, and nothing is sent to it.
    await dialog.getByLabel("URL").fill("https://pager.invalid/token");
    await dialog.getByRole("checkbox", { name: "Tell when a host goes online or offline" }).click();
    await dialog.getByRole("button", { name: /^Tell also when/ }).click();
    await dialog.getByRole("checkbox", { name: "A plugin is upgraded" }).click();
    await dialog.getByRole("button", { name: "Add channel" }).click();
    await expect(page.getByTestId("alert-channels-table")).toContainText("pager.invalid · host events · 1 other event");
    await expect(page.locator("body")).not.toContainText("pager.invalid/token");
    await page.getByTestId("alert-channels-table").getByRole("button", { name: "Details" }).click();
    await expect(page.getByText("No messages yet")).toBeVisible();

    await page.getByRole("button", { name: "Add channel" }).click();
    await dialog.getByRole("combobox", { name: "Kind" }).click();
    await page.getByRole("option", { name: "Telegram" }).click();
    await expect(dialog.getByText("How to set it up")).toBeVisible();
    await dialog.getByLabel("Name").fill("Chat");
    await dialog.getByRole("combobox", { name: "Language of the messages" }).click();
    await page.getByRole("option", { name: "简体中文" }).click();
    await dialog.getByLabel("Bot token").fill("123456789:AAEmade-up-token-of-no-bot");
    await dialog.getByLabel("Chat id").fill("-1001234567890");
    await dialog.getByRole("button", { name: "Add channel" }).click();
    await expect(page.getByTestId("alert-channels-table")).toContainText("Telegram · -1001234567890");
    await expect(page.locator("body")).not.toContainText("made-up-token");
    await page.mouse.move(0, 0); // The message that it was added covers the button, and stays while the mouse is on it.
    await page.getByRole("button", { name: "Edit Chat" }).click();
    await expect(dialog.getByRole("combobox", { name: "Language of the messages" })).toHaveText("简体中文");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Delete Chat" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete channel" }).click();
    await expect(page.getByTestId("alert-channels-table")).not.toContainText("Telegram");

    await page.getByRole("button", { name: "Delete Pager" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete channel" }).click();
    await expect(page.getByText("No channels")).toBeVisible();
});

test("a viewer reads, and is told who may change", async ({ page }) => {
    await fakeAlerts(page);
    await loginAsMember(page, "viewer");
    await page.goto(URL);
    await expect(rows(page)).toHaveCount(3);
    await expect(page.getByRole("button", { name: "Acknowledge" })).toHaveCount(0);
    await expect(page.getByRole("checkbox")).toHaveCount(0);
    await page.getByRole("link", { name: "Rules", exact: true }).click();
    await expect(page.getByText("You need permission to change alert rules and channels.")).toBeVisible();
    await expect(page.getByRole("switch", { name: "New SSH key" })).toBeDisabled();
});

test("the real server has seventeen rules and no alert", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await expect(page.getByRole("switch")).toHaveCount(17);
    await expect(page.getByRole("switch", { checked: true })).toHaveCount(12);
    await page.getByRole("link", { name: /^Alerts/ }).last().click();
    await expect(page.getByTestId("alerts-table")).toContainText(/No open alerts|Acknowledge/);
});
