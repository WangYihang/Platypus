import type { Page } from "@playwright/test";

import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { busyProject, emptyProject, fakeOverview, quietProject, secondPlugin } from "../fixtures/overview";
import { expect, test } from "../fixtures/test";

// The Overview starts with what needs attention (#530).
const URL = "/projects/default/overview";
const attention = (page: Page) => page.getByRole("region", { name: "Needs attention" });
const titles = (page: Page) => attention(page).getByRole("heading", { level: 3 });

test("each problem has a count, a sentence and one way on", async ({ page }) => {
    const state = busyProject();
    await fakeOverview(page, state);
    await loginAsAdmin(page);
    await page.goto(URL);

    await expect(titles(page)).toHaveText([
        "2 critical and 5 high security findings",
        "1 host awaiting approval",
        "3 hosts offline",
        "2 agents are too old for 3 plugin updates",
        "1 plugin has an update",
    ]);
    await expect(attention(page)).toContainText("files-ams-01, cache-fra-01 and ci-ams-03. The longest has been away for a day.");
    for (const [link, to] of [
        ["Open findings", /\/security\?severity=critical/],
        ["Review host", /\/hosts\/enrollment\/approvals$/],
        ["View hosts", /\/hosts\?status=offline&sort=last_seen&desc=true$/],
        ["Show hosts", /\/hosts\?agent=outdated&status=online$/],
    ] as const) {
        await attention(page).getByRole("link", { name: link, exact: true }).click();
        await expect(page).toHaveURL(to);
        await page.goBack();
        await expect(titles(page)).toHaveCount(5);
    }

    const fleet = page.getByRole("region", { name: "Fleet" });
    await expect(fleet).toContainText("15 of 18 hosts");
    await expect(fleet).toContainText("hub.example.com:7332");
    await expect(page.getByRole("img", { name: /Busiest at \d\d:00 with 12 sessions, 131 in total/ })).toBeVisible();
    await expect(page.getByRole("region", { name: "Top hosts" }).getByRole("listitem")).toHaveCount(5);
    await expect(page.getByRole("region", { name: "Recent activity" }).getByRole("listitem").nth(2)).toContainText(
        "db-fra-01session closed",
    );
    await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
    await expect(page.getByRole("main").locator("[data-slot=button][data-variant=default]")).toHaveText(["Enroll agent"]);
});

test("plugin updates open their bulk upgrade, after a choice when there are several", async ({ page }) => {
    const state = busyProject();
    const host = (name: string) => ({ id: `host-${name}`, agent_id: `agent-${name}`, hostname: name, online: true, approval_status: "approved" });
    await page.route(/\/api\/v1\/projects\/[^/]+\/hosts(\?|$)/, (route) =>
        route.fulfill({ json: { hosts: [host("web-fra-01"), host("api-fra-01"), host("db-fra-01")] } }),
    );
    await fakeOverview(page, state);
    await loginAsAdmin(page);
    await page.goto(URL);
    const review = attention(page).getByRole("button", { name: "Review upgrades…" });
    await review.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Upgrade com.platypus.sys-net-linux to 1.4.0 on 2 hosts");
    await expect(dialog).not.toContainText("db-fra-01");
    await dialog.getByRole("button", { name: "Cancel" }).click();

    state.plugins.push(secondPlugin());
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(attention(page)).toContainText("2 plugins have an update");
    await review.click();
    await page.getByRole("menuitem", { name: /sys-disk-linux 2.1.0/ }).click();
    await expect(dialog).toContainText("Upgrade com.platypus.sys-disk-linux to 2.1.0");
});

test("all clear says what it rests on", async ({ page }) => {
    const { release } = await fakeOverview(page, quietProject(), { slow: ["findings"] });
    await loginAsAdmin(page);
    await page.goto(URL);
    // Not before everything has answered.
    await expect(page.getByRole("region", { name: "Fleet" })).toContainText("16 of 18 hosts");
    await expect(page.getByTestId("attention-checking")).toBeVisible();
    await expect(titles(page)).toHaveCount(0);
    release();
    await expect(titles(page)).toHaveText(["Nothing needs attention"]);
    await expect(page.getByTestId("attention-checking")).toHaveCount(0);
    await expect(attention(page)).toContainText("2 hosts have been offline for more than 7 days");
    await expect(attention(page)).toContainText("1 host has not been scanned.");
});

test("a project without hosts says so", async ({ page }) => {
    await fakeOverview(page, emptyProject());
    await loginAsAdmin(page);
    await page.goto(URL);
    await expect(titles(page)).toHaveText(["No hosts yet"]);
    await expect(page.getByText("No sessions in the last 24 hours.")).toHaveCount(2);
    await page.getByRole("link", { name: "Enroll agent" }).click();
    await expect(page).toHaveURL(/\/hosts\?enroll=1$/);
});

test("a viewer sees what a viewer may open, and nothing is refused", async ({ page }) => {
    const { asked } = await fakeOverview(page, busyProject());
    const refused: string[] = [];
    page.on("response", (r) => {
        if (r.status() === 403) refused.push(r.url());
    });
    await loginAsMember(page, "viewer");
    await page.goto(URL);
    await expect(titles(page)).toHaveText(["2 critical and 5 high security findings", "3 hosts offline"]);
    await expect(page.getByTestId("attention-checking")).toHaveCount(0);
    await expect(page.getByRole("link", { name: "Enroll agent" })).toHaveCount(0);
    expect(asked).not.toContain("agents");
    expect(asked).not.toContain("plugins");
    expect(refused).toEqual([]);
});

test("a source that fails says so and leaves the rest", async ({ page }) => {
    const { broken } = await fakeOverview(page, quietProject(), { broken: ["findings", "stats"] });
    await loginAsAdmin(page);
    await page.goto(URL);
    await expect(attention(page).getByRole("alert")).toContainText("Could not load security findings");
    await expect(attention(page)).toContainText("Nothing else needs attention.");
    await expect(page.getByRole("region", { name: "Fleet" })).toContainText("Could not load");
    await expect(page.getByRole("region", { name: "Fleet" })).toContainText("16 of 18 hosts");
    await expect(page.getByText("Could not load the sessions")).toBeVisible();
    broken.clear();
    await attention(page).getByRole("button", { name: "Retry" }).click();
    await expect(titles(page)).toHaveText(["Nothing needs attention"]);
});

test("fits a phone", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await fakeOverview(page, busyProject());
    await loginAsAdmin(page);
    await page.goto(URL);
    await expect(titles(page)).toHaveCount(5);
    const row = page.getByTestId("attention-offline");
    const text = (await row.locator("p").boundingBox())!;
    const button = (await row.getByRole("link").boundingBox())!;
    expect(button.y).toBeGreaterThan(text.y + text.height);
    expect(button.x).toBe(text.x);
    const overflow = await page.evaluate(() =>
        [...document.querySelectorAll("main, main *")].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).length,
    );
    expect(overflow).toBe(0);
});
