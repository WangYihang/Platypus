import { type Page, expect } from "@playwright/test";

/** Waits until the page has its heading and nothing on it says that it loads. */
export async function loaded(page: Page): Promise<void> {
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
    await expect(page.locator("[data-slot=skeleton], [data-slot=spinner], [aria-busy=true]")).toHaveCount(0);
    await faded(page);
}

/** While something fades in, its colours are weaker. */
export const faded = (page: Page) =>
    page.evaluate(async () => {
        await Promise.allSettled(document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity).map((a) => a.finished));
    });
