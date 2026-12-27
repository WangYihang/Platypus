// The network in the past, and the forecast of a disk, in both worlds.

import { expectAccessible } from "../fixtures/axe";
import { expect, test } from "./site";

/** By the clock of the office: the outage is there also when the night is still to come. All hours: demo/world/clock.test.ts. */
const HOURS = ["00:15", "14:00"];

/** The bar of the demo, the link that only the keyboard shows, and the picture itself, which the list tells in words. */
const BUT = ["[data-testid=demo-bar]", 'a[href="#main"]', ".react-flow"];

const WORLDS = [
    {
        lang: "en", offset: "+01:00", at: "", host: "host-files-01", list: /^Changes/, lost: /files-01 went offline, and with it/,
        past: "Looking at the past", play: "Play", now: "Back to now", time: "Time", full: /will be full in about \d+ days?/,
    },
    {
        lang: "zh", offset: "+08:00", at: "plant/", host: "host-mes-01", list: /^变动/, lost: /mes-01 ?离线，经由它连接的/,
        past: "正在查看过去", play: "播放", now: "回到现在", time: "时间", full: /约 \d+ 天后写满/,
    },
] as const;

for (const w of WORLDS) {
    for (const hour of HOURS) test(`plays the night of the outage at ${hour} (${w.lang})`, async ({ page, demo }) => {
        await page.clock.install({ time: `2026-12-22T${hour}:00${w.offset}` });
        await demo.open(`${w.at}hosts/topology`, w.lang);
        await page.getByRole("button", { name: w.list }).click();
        const lost = page.getByRole("button", { name: w.lost });
        await expect(lost).toBeVisible();
        await expectAccessible(page, BUT);

        await lost.click();
        await expect(page.getByText(w.past)).toBeVisible();
        await expectAccessible(page, BUT);

        const time = page.getByRole("slider", { name: w.time, exact: true });
        const before = Number(await time.getAttribute("aria-valuenow"));
        await page.getByRole("button", { name: w.play, exact: true }).click();
        await expect.poll(async () => Number(await time.getAttribute("aria-valuenow"))).toBeGreaterThan(before);
        await page.getByRole("button", { name: w.now }).click();
        await expect(page.getByText(w.past)).toBeHidden();
    });

    // The page is dark on a system that is not. On a phone all of the last change can be read.
    test(`has numbers on a ground of their own, and the last change in full (${w.lang})`, async ({ page, demo }) => {
        await page.emulateMedia({ colorScheme: "light" });
        await page.clock.install({ time: `2026-12-22T14:00:00${w.offset}` });
        await demo.open(`${w.at}hosts/topology`, w.lang);
        const grounds = page.locator(".react-flow__edges rect");
        await expect(grounds.first()).toBeAttached();
        expect(await grounds.first().evaluate((e) => getComputedStyle(e).fill)).toBe("rgb(20, 20, 20)");

        await page.setViewportSize({ width: 390, height: 844 });
        const last = page.getByRole("status").getByRole("button");
        await expect(last).toBeVisible();
        const cutOff = () => last.locator("span").evaluateAll((all) => all.some((e) => e.scrollHeight > e.clientHeight + 1 && e.clientHeight > 0 || getComputedStyle(e).textOverflow === "ellipsis" && e.scrollWidth > e.clientWidth));
        await expect.poll(cutOff).toBe(false);
    });

    test(`says when the disk will be full (${w.lang})`, async ({ page, demo }) => {
        for (const view of ["usage", "disk-space"]) {
            await demo.open(`${w.at}hosts/${w.host}/${view}`, w.lang);
            await expect(page.locator("#main").getByText(w.full).filter({ visible: true }).first()).toBeVisible();
            await expectAccessible(page, BUT);
        }
    });
}
