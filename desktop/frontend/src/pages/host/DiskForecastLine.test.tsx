import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setLanguage } from "@/i18n";

import DiskForecastLine from "./DiskForecastLine";

function at(now: string, tz: string, full_on = "2026-12-31") {
    vi.stubEnv("TZ", tz);
    vi.useFakeTimers({ now: new Date(now), toFake: ["Date"] });
    const { unmount } = render(<DiskForecastLine of={{ mountpoint: "/var/lib/pgsql", full_on, used_percent: 88, growth_per_day: 2 }} />);
    const text = screen.getByTestId("disk-forecast").textContent;
    unmount();
    return text;
}

afterEach(async () => {
    vi.useRealTimers();
    vi.unstubAllEnvs();
    await setLanguage("en-US");
});

describe("<DiskForecastLine>", () => {
    // One moment that is the 25th in Honolulu and London, and the 26th in Shanghai.
    it.each([
        ["Pacific/Honolulu", 6],
        ["Europe/London", 6],
        ["Asia/Shanghai", 5],
    ])("counts the days to the same date in %s", (tz, days) => {
        expect(at("2026-12-25T20:00:00Z", tz)).toBe(`At the rate of the last 17 days, /var/lib/pgsql will be full in about ${days} days (around December 31).`);
    });

    it("has no date once the day has come", () => {
        expect(at("2026-12-30T12:00:00Z", "UTC")).toContain("in about 1 day (around December 31)");
        for (const now of ["2026-12-31T00:00:00Z", "2027-01-01T12:00:00Z"]) expect(at(now, "UTC")).toBe("At the rate of the last 17 days, /var/lib/pgsql will be full within a day.");
    });

    it("counts calendar days over a change of the clock", () => {
        expect(at("2026-03-28T12:00:00Z", "Europe/Berlin", "2026-03-30")).toContain("in about 2 days");
    });

    it("reads in Chinese", async () => {
        await setLanguage("zh-CN");
        expect(at("2026-12-25T12:00:00Z", "UTC")).toBe("按最近 17 天的增长，/var/lib/pgsql 约 6 天后写满（12月31日前后）。");
    });
});
