import { type Page, expect } from "@playwright/test";

/** Waits until the page has its heading and nothing on it says that it loads. */
export async function loaded(page: Page): Promise<void> {
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
    await expect(page.locator("[data-slot=skeleton], [data-slot=spinner], [aria-busy=true]")).toHaveCount(0);
}
