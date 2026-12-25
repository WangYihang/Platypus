// The network in the past, and the forecast of a disk, in both worlds.

import { expectAccessible } from "../fixtures/axe";
import { expect, test } from "./site";

/** The bar of the demo, the link that only the keyboard shows, and the picture itself, which the list tells in words. */
const BUT = ["[data-testid=demo-bar]", 'a[href="#main"]', ".react-flow"];

const WORLDS = [
    {
        lang: "en", at: "", host: "host-files-01", list: /^Changes/, lost: /files-01 went offline, and with it/,
        past: "Looking at the past", play: "Play", now: "Back to now", time: "Time", full: /will be full in about \d+ days?/,
    },
    {
        lang: "zh", at: "plant/", host: "host-mes-01", list: /^变动/, lost: /mes-01 ?离线，经由它连接的/,
        past: "正在查看过去", play: "播放", now: "回到现在", time: "时间", full: /约 \d+ 天后写满/,
    },
] as const;

for (const w of WORLDS) {
    test(`plays the night of the outage (${w.lang})`, async ({ page, demo }) => {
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

    test(`says when the disk will be full (${w.lang})`, async ({ page, demo }) => {
        for (const view of ["usage", "disk-space"]) {
            await demo.open(`${w.at}hosts/${w.host}/${view}`, w.lang);
            await expect(page.locator("#main").getByText(w.full).filter({ visible: true }).first()).toBeVisible();
            await expectAccessible(page, BUT);
        }
    });
}
