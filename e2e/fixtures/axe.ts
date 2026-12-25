import { AxeBuilder } from "@axe-core/playwright";
import { type Page, expect } from "@playwright/test";

/** WCAG 2.2 A and AA, and good practice. */
const TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"];
/** Still tried out by axe: it takes hidden initials and numbers for the name. */
const UNSURE = ["label-content-name-mismatch"];

/** What axe finds in the way of a screen reader or a keyboard, but not in these selectors. */
export async function barriers(page: Page, but: string[] = []): Promise<string[]> {
    const axe = new AxeBuilder({ page }).withTags(TAGS).disableRules(UNSURE);
    for (const selector of [".tsqd-parent-container", ...but]) axe.exclude(selector);
    const { violations } = await axe.analyze();
    return violations.flatMap(({ id, nodes }) => nodes.map((n) => `${id}   in ${n.html.slice(0, 160)}`));
}

/** Nothing of that on a desktop and on a phone, and nothing wider than it. */
export async function expectAccessible(page: Page, but: string[] = []) {
    const before = page.viewportSize()!;
    for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 900 });
        // While something fades in, its colours are weaker.
        await page.evaluate(() => Promise.allSettled(document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity).map((a) => a.finished)));
        expect(await barriers(page, but)).toEqual([]);
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    }
    await page.setViewportSize(before);
}
