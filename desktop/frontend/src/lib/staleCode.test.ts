// @vitest-environment jsdom
import { toast } from "sonner";
import { beforeEach, expect, it, vi } from "vitest";

import { canReload, isMissingCode, sayReloaded } from "./staleCode";

beforeEach(() => sessionStorage.clear());

it("knows the errors of the browsers for code that is gone", () => {
    for (const message of [
        "Failed to fetch dynamically imported module: https://x/assets/a.js",
        "error loading dynamically imported module: https://x/assets/a.js",
        "Importing a module script failed.",
        "Unable to preload CSS for /assets/a.css",
    ]) {
        expect(isMissingCode(new TypeError(message))).toBe(true);
    }
    expect(isMissingCode(new Error("x is undefined"))).toBe(false);
    expect(isMissingCode(undefined)).toBe(false);
});

it("loads again once a minute at most, and says so once", () => {
    vi.useFakeTimers();
    const info = vi.spyOn(toast, "info");
    try {
        expect(canReload()).toBe(true);
        sayReloaded();
        sessionStorage.setItem("platypus.reloaded_for_code", JSON.stringify({ at: Date.now() }));
        expect(canReload()).toBe(false);
        sayReloaded();
        sayReloaded();
        vi.advanceTimersByTime(61_000);
        expect(info).toHaveBeenCalledTimes(1);
        expect(canReload()).toBe(true);
    } finally {
        vi.useRealTimers();
    }
});
