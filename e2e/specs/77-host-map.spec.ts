import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// The host map (/hosts/map): the places are made up, their hosts are those
// of the fake fleet.
const MAP = "/projects/default/hosts/map";
const place = (country_code: string, city: string, lat: number, lon: number, hosts: number, online: number) => ({
    id: `${country_code}|${city}|${city}`,
    country: country_code,
    country_code,
    province: city,
    city,
    precision: "city",
    lat,
    lon,
    hosts,
    online,
});
const PLACES = [
    place("CN", "Suzhou", 31.3, 120.6, 3, 2),
    place("CN", "Shanghai", 31.2, 121.5, 2, 2),
    place("US", "San Jose", 37.3, -121.9, 1, 0),
];

async function openMap(page: Page, over = {}) {
    await fakeFleet(page);
    const asked: string[] = [];
    await page.route(/\/api\/v1\/projects\/[^/]+\/hosts\/places$/, (route) => {
        asked.push("places");
        return route.fulfill({
            json: { places: PLACES, no_address: { hosts: 4, online: 1 }, unknown: { hosts: 0, online: 0 }, database: true, ...over },
        });
    });
    page.on("request", (r) => {
        const url = new URL(r.url());
        if (/MapPanel|hostmap/.test(url.pathname)) asked.push("code");
        if (url.searchParams.has("place")) asked.push(url.searchParams.get("place")!);
    });
    await loginAsAdmin(page);
    await page.goto("/projects/default/hosts");
    await expect(page.getByTestId("hosts-table").getByText("web-fra-01").first()).toBeVisible();
    // Nothing of the map is loaded with the list.
    expect(asked).toEqual([]);
    await page.getByTestId("hosts-view-switch").getByRole("tab", { name: "Map" }).click();
    await expect(page).toHaveURL(MAP);
    return asked;
}
const map = (page: Page) => page.getByRole("group", { name: /^Map of the hosts/ });
const list = (page: Page) => page.getByRole("region", { name: "Places" });

for (const width of [1440, 390]) {
    test(`the map shows places and opens their hosts, at ${width} px`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        const asked = await openMap(page);
        // Two cities close together are one marker.
        const near = map(page).getByRole("button", { name: "Suzhou and 1 more place, 5 hosts, 4 online" });
        await expect(near).toBeVisible();
        await expect(list(page).getByRole("button", { name: /^No public address, 4 hosts, 1 online/ })).toBeVisible();
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);

        // It opens the places, and a place its hosts.
        await near.click();
        await expect(list(page).getByRole("heading", { name: "2 places close together" })).toBeVisible();
        await list(page).getByRole("button", { name: /^Suzhou/ }).click();
        await expect(list(page).getByRole("link", { name: "web-fra-01" })).toBeVisible();
        expect(asked).toContain("CN|Suzhou|Suzhou");
        await list(page).getByRole("button", { name: "All places" }).click();

        // A marker takes the keyboard.
        await page.getByRole("button", { name: "Show all hosts" }).click();
        const far = map(page).getByRole("button", { name: "San Jose, 1 host, 0 online" });
        await far.focus();
        await page.keyboard.press("Enter");
        await expect(list(page).getByRole("heading", { name: "San Jose" })).toBeVisible();
    });
}

test("the globe hides its far side, turns to a place and is remembered", async ({ page }) => {
    await openMap(page);
    await page.getByRole("radio", { name: "Globe" }).click();
    const far = map(page).getByRole("button", { name: /^San Jose/ });
    await expect(far).toBeHidden();
    await list(page).getByRole("button", { name: /^San Jose/ }).click();
    await expect(far).toBeVisible();
    await page.reload();
    await expect(page.getByRole("radio", { name: "Globe" })).toBeChecked();
});

test("a globe that nobody touches turns, unless less motion is wanted", async ({ page }) => {
    await openMap(page);
    await page.getByRole("radio", { name: "Globe" }).click();
    const at = () => map(page).getByRole("button", { name: /^Suzhou/ }).boundingBox();
    await page.reload();
    const start = await at();
    await expect.poll(at).not.toEqual(start);

    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.reload();
    const still = await at();
    await page.waitForTimeout(500); // time to turn, which must not happen
    expect(await at()).toEqual(still);
});

test("without a location database the map says so", async ({ page }) => {
    await openMap(page, { places: [], database: false });
    await expect(page.getByText("The location database is not installed")).toBeVisible();
    await expect(map(page)).toHaveCount(0);
});

test("the refresh button counts again and leaves the map where the user put it", async ({ page }) => {
    const over = { places: PLACES };
    const asked = await openMap(page, over);
    // Opening a place moves the map to it.
    await list(page).getByRole("button", { name: /^San Jose/ }).click();
    const open = map(page).getByRole("button", { name: /^San Jose/ });
    // The markers move with the map until it rests.
    let at = await open.boundingBox();
    await expect
        .poll(async () => {
            const was = at;
            at = await open.boundingBox();
            return JSON.stringify(was) === JSON.stringify(at);
        })
        .toBe(true);
    const before = asked.filter((a) => a === "places").length;

    over.places = PLACES.map((p) => ({ ...p, online: p.hosts }));
    await page.getByTestId("top-bar-refresh").click();
    await expect(open).toHaveAccessibleName("San Jose, 1 host, 1 online");
    // The new name can move the marker by a fraction of a pixel.
    const now = await open.boundingBox();
    expect(Math.abs(now!.x - at!.x)).toBeLessThan(2);
    expect(Math.abs(now!.y - at!.y)).toBeLessThan(2);
    await expect(list(page).getByRole("heading", { name: "San Jose" })).toBeVisible();
    expect(asked.filter((a) => a === "places")).toHaveLength(before + 1);
});
