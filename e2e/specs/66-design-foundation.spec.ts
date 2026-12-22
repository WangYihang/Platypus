import type { Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID } from "../fixtures/env";

// The design foundation (#527) as the browser renders it: quiet borders,
// Geist Sans for text, Geist Mono for machine values, muted text that
// can be read. src/__tests__/designTokens.test.ts covers the tokens.
const P = "/projects/default";
// ready is text only the loaded page has. The host list has no muted text
// once it is loaded.
const PAGES = {
    hosts: { url: `${P}/hosts`, ready: /^Online$/, muted: false },
    "host info": { url: `${P}/hosts/${BASELINE_HOST_ID}/info`, ready: "Kernel", muted: true },
    "admin settings": { url: "/admin/settings", ready: "Access token TTL", muted: true },
};

// audit reads every visible element once; colours go through a canvas,
// which turns any CSS colour into RGBA bytes.
async function audit(page: Page) {
    return page.evaluate(() => {
        const ctx = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
        const cache = new Map<string, number[]>();
        const rgba = (css: string) => {
            const known = cache.get(css);
            if (known) return known;
            ctx.clearRect(0, 0, 1, 1);
            ctx.fillStyle = css;
            ctx.fillRect(0, 0, 1, 1);
            const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
            const out = [r, g, b, a / 255];
            cache.set(css, out);
            return out;
        };
        const over = (top: number[], under: number[]) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3]));
        const background = (el: Element | null): number[] =>
            el ? over(rgba(getComputedStyle(el).backgroundColor), background(el.parentElement)) : [0, 0, 0];
        const luminance = (c: number[]) => {
            const [r, g, b] = c.map((v) => v / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
            return 0.2126 * r + 0.7152 * g + 0.0722 * b;
        };
        const token = (name: string) => rgba(getComputedStyle(document.documentElement).getPropertyValue(name)).join();
        const muted = token("--color-text-muted");

        const brightBorders: string[] = [];
        const lowMuted: string[] = [];
        let borders = 0;
        let mutedTexts = 0;
        for (const el of document.querySelectorAll("#root *")) {
            const cs = getComputedStyle(el);
            const name = `${el.tagName.toLowerCase()} "${(el.textContent ?? "").trim().slice(0, 40)}"`;
            // Border-bottom, not all sides: rows, headers, cards and inputs all have one.
            if (el instanceof HTMLElement && cs.borderBottomStyle === "solid" && parseFloat(cs.borderBottomWidth) === 1) {
                borders++;
                // Near-white is what Tailwind's currentColor default gave. A
                // checked checkbox is filled white: no line to see there.
                const [r, g, b, a] = rgba(cs.borderBottomColor);
                const filled = cs.borderBottomColor === cs.backgroundColor;
                if (a > 0 && !filled && Math.min(r, g, b) > 200) brightBorders.push(name);
            }
            const ownText = [...el.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim());
            if (ownText && rgba(cs.color).join() === muted) {
                mutedTexts++;
                const [hi, lo] = [luminance(rgba(cs.color).slice(0, 3)), luminance(background(el))].sort((x, y) => y - x);
                const ratio = (hi + 0.05) / (lo + 0.05);
                if (ratio < 4.5) lowMuted.push(`${name}: ${ratio.toFixed(2)}`);
            }
        }
        return { borders, mutedTexts, brightBorders, lowMuted };
    });
}

for (const [name, { url, ready, muted }] of Object.entries(PAGES)) {
    test(`${name}: quiet borders and readable muted text`, async ({ page }) => {
        await loginAsAdmin(page);
        await page.goto(url);
        await expect(page.getByText(ready).first()).toBeVisible();
        const found = await audit(page);
        expect(found.borders).toBeGreaterThan(0);
        if (muted) expect(found.mutedTexts).toBeGreaterThan(0);
        expect(found.brightBorders).toEqual([]);
        expect(found.lowMuted).toEqual([]);
    });
}

test("text is Geist Sans, machine values are Geist Mono, both bundled", async ({ page }) => {
    const fontRequests: string[] = [];
    page.on("request", (r) => {
        if (r.resourceType() === "font") fontRequests.push(r.url());
    });
    await loginAsAdmin(page);
    await page.goto(PAGES.hosts.url);

    const family = (text: string) =>
        page.getByText(text, { exact: true }).first().evaluate((el) => getComputedStyle(el).fontFamily.split(",")[0].replaceAll('"', ""));
    // The skeleton has the same headings: wait for the loaded table.
    const address = page.locator("tbody").getByText(/^\d+\.\d+\.\d+\.\d+$/).first();
    await expect(address).toBeVisible();
    expect(await family("Primary IP")).toBe("Geist");
    expect(await family("Last seen")).toBe("Geist");
    expect(await address.evaluate((el) => getComputedStyle(el).fontFamily)).toMatch(/^"Geist Mono"/);

    // The faces loaded, from this app and not from the network.
    const loaded = await page.evaluate(async () => {
        await document.fonts.ready;
        return [...document.fonts].filter((f) => f.status === "loaded").map((f) => f.family.replaceAll('"', ""));
    });
    expect(loaded).toEqual(expect.arrayContaining(["Geist", "Geist Mono"]));
    const app = new URL(page.url()).origin;
    expect(fontRequests.filter((u) => new URL(u).origin !== app)).toEqual([]);
});
