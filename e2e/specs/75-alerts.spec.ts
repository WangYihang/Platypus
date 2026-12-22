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

test("a rule turned off asks first, one turned on does not", async ({ page }) => {
    const { calls } = await fakeAlerts(page);
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await expect(page.getByText("Logins and the SSH audit are collected every hour")).toBeVisible();
    await expect(page.getByText(/only a baseline/)).toBeVisible();
    await page.getByRole("switch", { name: "Host offline" }).click();
    await expect(page.getByRole("switch", { name: "Host offline" })).toBeChecked();
    await page.getByRole("switch", { name: "New SSH key" }).click();
    await expect(page.getByRole("alertdialog")).toContainText("Its open alerts are resolved");
    expect(calls).toEqual(['PATCH /alert_rules/rule-host_offline {"enabled":true}']);
    await page.getByRole("button", { name: "Turn off" }).click();
    await expect(page.getByRole("switch", { name: "New SSH key" })).not.toBeChecked();
});

test("a viewer reads, and is told who may change", async ({ page }) => {
    await fakeAlerts(page);
    await loginAsMember(page, "viewer");
    await page.goto(URL);
    await expect(rows(page)).toHaveCount(3);
    await expect(page.getByRole("button", { name: "Acknowledge" })).toHaveCount(0);
    await expect(page.getByRole("checkbox")).toHaveCount(0);
    await page.getByRole("link", { name: "Rules", exact: true }).click();
    await expect(page.getByText("Only an admin can turn rules on or off.")).toBeVisible();
    await expect(page.getByRole("switch", { name: "New SSH key" })).toBeDisabled();
});

test("the real server has five rules and no alert", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto(`${URL}/rules`);
    await expect(page.getByRole("switch")).toHaveCount(5);
    await expect(page.getByRole("switch", { checked: true })).toHaveCount(3);
    await page.getByRole("link", { name: /^Alerts/ }).last().click();
    await expect(page.getByTestId("alerts-table")).toContainText(/No open alerts|Acknowledge/);
});
