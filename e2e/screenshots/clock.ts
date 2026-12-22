import type { Page } from "@playwright/test";

// The time in every image: just after the shell history of
// fixtures/inventory.ts, so that retaking an unchanged page gives the same
// image. The fixtures count back from Date.now(), some of them when they are
// loaded, so import this file before them.
const NOW = Date.parse("2026-03-03T08:00:00Z");
Date.now = () => NOW;

// stopClock does the same in the page. Not page.clock: that replaces the
// timers and performance.now() too, and the app then never leaves "Loading…".
export async function stopClock(page: Page): Promise<void> {
    await page.addInitScript((now) => {
        window.Date = new Proxy(Date, {
            construct: (target, args) => Reflect.construct(target, args.length ? args : [now]),
        });
        Date.now = () => now;
    }, NOW);
}
