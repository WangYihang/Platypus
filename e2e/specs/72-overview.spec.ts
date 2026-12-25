import type { Locator, Page } from "@playwright/test";

import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { busyProject, emptyProject, fakeOverview, fakeTopology, quietProject, secondPlugin } from "../fixtures/overview";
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
    await expect(fleet).toContainText("platypus.example.com:9443");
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
    await expect(dialog).toContainText("Upgrade com.platypus.sys-net-linux to 1.1.1 on 2 hosts");
    await expect(dialog).not.toContainText("db-fra-01");
    await dialog.getByRole("button", { name: "Cancel" }).click();

    state.plugins.push(secondPlugin());
    await page.getByTestId("top-bar-refresh").click();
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
    await expect(card(page)).toHaveCount(0);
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

const card = (page: Page) => page.getByRole("region", { name: "Hosts", exact: true });
const map = (page: Page) => card(page).getByRole("group", { name: /^Map of the hosts/ });

for (const width of [1440, 390]) {
    test(`the hosts are on a map or in a topology, at ${width} px`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        const { asked } = await fakeOverview(page, busyProject());
        await fakeTopology(page, asked);
        const code: string[] = [];
        page.on("request", (r) => {
            const lazy = /OverviewMap|HostTopology|xyflow/.exec(r.url())?.[0];
            if (lazy) code.push(lazy);
        });
        await loginAsAdmin(page);
        await page.goto(URL);

        // The map, and nothing of the topology.
        const frankfurt = map(page).getByRole("button", { name: /^Frankfurt/ });
        await expect(frankfurt).toBeVisible();
        expect(asked).toContain("places");
        expect(asked).not.toContain("topology");
        expect(new Set(code)).toEqual(new Set(["OverviewMap"]));
        const size = await card(page).boundingBox();
        await page.route(/\/hosts\?.*place=/, (route) =>
            route.fulfill({ json: { hosts: [{ id: "host-web-fra-01", hostname: "web-fra-01", online: true, approval_status: "approved" }], total: 1 } }),
        );
        await map(page).getByRole("button", { name: /^San Jose/ }).click();
        const places = card(page).getByRole("region", { name: "Places" });
        await expect(places.getByRole("link", { name: "web-fra-01" })).toHaveAttribute("href", /\/hosts\/host-web-fra-01/);
        await places.getByRole("button", { name: "All places" }).click();
        await expect(places.getByRole("button", { name: /^San Jose/ })).toBeFocused();
        expect((await card(page).boundingBox())!.height).toBe(size!.height);

        // The topology, which is remembered and then loaded alone.
        await card(page).getByRole("tab", { name: "Topology" }).click();
        await expect(card(page).getByRole("group", { name: "Topology of 8 hosts with 8 connections" })).toBeVisible();
        asked.length = code.length = 0;
        await page.reload();
        const host = card(page).getByRole("link", { name: /^web-sjc-01, .*140 ms, connected through web-fra-01$/ });
        await expect(host).toBeVisible();
        expect(asked).toContain("topology");
        expect(code).not.toContain("OverviewMap");
        // On a phone the map has its list below it.
        if (width > 640) expect((await card(page).boundingBox())!.height).toBe(size!.height);
        await expect(host).toHaveAttribute("href", "/projects/default/hosts/host-web-sjc-01/info");
        await host.press("Enter");
        await expect(page.getByRole("dialog")).toContainText("web-sjc-01");
        await page.keyboard.press("Escape");
        await expect(page.getByRole("dialog")).toHaveCount(0);
        await expect(host).toBeFocused();

        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
        await card(page).getByRole("link", { name: "Open full view" }).click();
        await expect(page).toHaveURL(/\/hosts\/topology$/);
    });
}

test("the page scrolls over the hosts, which zoom with ctrl", async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 600 });
    await fakeOverview(page, busyProject());
    await fakeTopology(page);
    await loginAsAdmin(page);
    await page.goto(URL);
    const frankfurt = map(page).getByRole("button", { name: /^Frankfurt/ });
    await expect(frankfurt).toBeVisible();
    const top = async () => (await card(page).boundingBox())!.y;
    const scrollOver = async (picture: Locator) => {
        await picture.scrollIntoViewIfNeeded();
        await picture.hover();
        const start = await top();
        await page.mouse.wheel(0, 40);
        await expect.poll(top).toBe(start - 40);
        await page.keyboard.down("Control");
        await page.mouse.wheel(0, -40);
        await page.keyboard.up("Control");
    };
    const size = async () => {
        const [a, b] = [await frankfurt.boundingBox(), await map(page).getByRole("button", { name: /^São Paulo/ }).boundingBox()];
        return Math.round(b!.y - a!.y);
    };
    const before = await size();
    await scrollOver(map(page));
    await expect.poll(size).toBeGreaterThan(before);

    await card(page).getByRole("tab", { name: "Topology" }).click();
    const host = card(page).getByRole("link", { name: /^web-fra-01/ });
    const width = (await host.boundingBox())!.width;
    await scrollOver(card(page).getByRole("group", { name: /^Topology/ }));
    await expect.poll(async () => (await host.boundingBox())!.width).toBeGreaterThan(width);
});

test("hosts at no known place are in the topology, and the map says so", async ({ page }) => {
    const state = busyProject();
    state.places = { ...state.places, places: [], unknown: { hosts: 17, online: 14, alerts: 0 } };
    await fakeOverview(page, state);
    await fakeTopology(page);
    await loginAsAdmin(page);
    await page.goto(URL);
    const host = card(page).getByRole("link", { name: /^web-fra-01/ });
    await expect(host).toBeVisible();
    await card(page).getByRole("tab", { name: "Flat" }).click();
    await expect(card(page)).toContainText("No host has a known place");
    await card(page).getByRole("button", { name: "Show topology" }).click();
    await expect(host).toBeVisible();
});

test.describe("with a finger", () => {
    test.skip(({ browserName }) => browserName !== "chromium", "the swipes go through Chromium's protocol");
    test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

    test("the page scrolls over the hosts, and a tap opens one", async ({ page }) => {
        await fakeOverview(page, busyProject());
        await fakeTopology(page);
        await loginAsAdmin(page);
        await page.goto(URL);
        await expect(map(page).getByRole("button", { name: /^Frankfurt/ })).toBeVisible();
        const touch = await page.context().newCDPSession(page);
        const top = async () => (await card(page).boundingBox())!.y;
        const swipeUp = async () => {
            await card(page).evaluate((e) => e.scrollIntoView({ block: "center" }));
            const start = await top();
            const at = (y: number) => [{ x: 210, y: start + 260 - y }];
            await touch.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(0) });
            for (let y = 10; y <= 120; y += 10) {
                await touch.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: at(y) });
            }
            // The page glides on, and a tap would only stop it.
            const glide = await page.evaluateHandle(() => ({
                end: new Promise((done) => document.addEventListener("scrollend", done, { capture: true, once: true })),
            }));
            await touch.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
            await glide.evaluate(async ({ end }) => void (await end));
            expect(await top()).toBeLessThan(start - 60);
        };
        await swipeUp();
        await card(page).getByRole("tab", { name: "Topology" }).tap();
        const graph = card(page).getByRole("group", { name: /^Topology/ });
        const host = graph.getByRole("link").first();
        await expect(host).toBeVisible();
        await swipeUp();
        // The end of a swipe is not a tap.
        await expect(page.getByRole("dialog")).toHaveCount(0);

        await host.tap();
        await expect(page.getByRole("dialog")).toHaveCount(1);
    });
});
