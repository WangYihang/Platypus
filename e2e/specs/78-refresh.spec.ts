import type { Page } from "@playwright/test";

import { loginAsAdmin } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";
import { expect, test } from "../fixtures/test";

// One button in the top bar loads any page again, and changes nothing else
// about it.

const P = "/projects/default";
const refresh = (page: Page) => page.getByRole("button", { name: "Refresh", exact: true });

// count counts the requests whose URL matches.
function count(page: Page, url: RegExp) {
    const seen = { n: 0 };
    page.on("request", (r) => void (url.test(r.url()) && seen.n++));
    return seen;
}

test("every page has it once, also on a phone", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    for (const path of [
        "/projects",
        "/marketplace",
        "/account",
        "/admin/users",
        `${P}/overview`,
        `${P}/hosts`,
        `${P}/hosts/host-web/services`,
        `${P}/activity/sessions`,
        `${P}/alerts/channels`,
        `${P}/settings/members`,
        `${P}/inventory?kind=logins`,
    ]) {
        await page.goto(path);
        await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
        await expect(page).toHaveURL((url) => url.pathname.startsWith(path.split("?")[0]));
        for (const width of [1440, 390]) {
            await page.setViewportSize({ width, height: 900 });
            await expect(refresh(page)).toHaveCount(1);
            await expect(refresh(page)).toBeInViewport({ ratio: 1 });
        }
    }
});

test("a list loads again and keeps its filters, scroll position and ticks", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await fakeFleet(page, { more: 120 });
    // The real server behind the made-up hosts says when its own agent changes,
    // and the list then loads again by itself.
    await page.routeWebSocket(/\/notify/, () => {});
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts?status=online`);
    const table = page.getByTestId("hosts-table");
    const ticked = table.getByRole("row").nth(2).getByRole("checkbox");
    await ticked.check();
    const scrollTop = (set?: number) =>
        table.evaluate((el, y) => {
            const s = el.closest(".overflow-auto")!;
            if (y !== undefined) s.scrollTop = y;
            return s.scrollTop;
        }, set);
    expect(await scrollTop(300)).toBe(300);

    const asked = count(page, /\/hosts\?.*status=online/);
    await refresh(page).click();
    await expect.poll(() => asked.n).toBe(1);
    await expect(refresh(page)).not.toHaveAttribute("aria-busy", "true");
    expect(await scrollTop()).toBe(300);
    await expect(ticked).toBeChecked();
    await expect(page).toHaveURL(/status=online/);
    // A click closes its tooltip until the pointer comes back.
    await page.mouse.move(0, 0);
    await refresh(page).hover();
    await expect(page.getByRole("tooltip")).toContainText(/Loaded at .* or later/);
});

test("a host's live view asks the host again", async ({ page }) => {
    await fakeFleet(page);
    let n = 0;
    await page.route(/\/agents\/bulk\/plugin_call/, (route) => {
        const units = [{ name: `unit-${++n}`, load: "loaded", active: "active", sub: "running", description: "" }];
        const payload = Buffer.from(JSON.stringify({ units })).toString("base64");
        return route.fulfill({ json: { results: [{ agent_id: "a", ok: true, payload }] } });
    });
    await loginAsAdmin(page);
    await page.goto(`${P}/hosts/host-web/services`);
    const name = page.getByTestId("services-table").getByText(/^unit-\d+$/);
    await expect(name).toBeVisible();
    const before = await name.innerText();
    await refresh(page).focus();
    await page.keyboard.press("Enter");
    await expect(name).not.toHaveText(before);
    await expect(refresh(page)).toBeFocused();
});

test("an audited search repeats only when asked to", async ({ page }) => {
    await fakeFleet(page);
    await loginAsAdmin(page);
    const searches = count(page, /\/inventory\/auth-events\/search/);
    await page.goto(`${P}/inventory?kind=logins`);
    await expect(page.getByRole("table").getByRole("row").nth(1)).toBeVisible();
    expect(searches.n).toBe(1);
    await refresh(page).click();
    await expect.poll(() => searches.n).toBe(2);
});
