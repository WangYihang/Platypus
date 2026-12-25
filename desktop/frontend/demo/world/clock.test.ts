import { afterEach, expect, it, vi } from "vitest";

afterEach(() => vi.useRealTimers());

it.each(["Europe/Amsterdam", "Asia/Shanghai"])("has the outage within the last day at any hour in %s", async (timezone) => {
    vi.useFakeTimers({ toFake: ["Date"] });
    const midnight = Date.UTC(2026, 11, 22) / 1000;
    for (let opened = midnight; opened < midnight + 86_400; opened += 600) {
        vi.setSystemTime(opened * 1000);
        vi.resetModules();
        const { clockOf, outageOf } = await import("./clock");
        const { lost, back } = outageOf(clockOf(timezone));
        expect(opened - lost).toBeLessThan(23 * 3600);
        // The last host has its way again five minutes after that.
        expect(opened - back).toBeGreaterThan(5 * 60);
    }
});
