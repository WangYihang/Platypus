import { act, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Display as Numbers } from "@/lib/api";
import { ApiError } from "@/lib/apiError";

const api = vi.hoisted(() => ({ readDisplay: vi.fn() }));
vi.mock("@/lib/api", () => api);

import Display from "./Display";
import Unattended from "./Unattended";
import { askAgainIn } from "./useDisplay";
import { lines } from "./UsageView";
import { viewsOf } from "./Wall";

const NOON = Date.parse("2026-03-02T12:00:00Z");
const NONE = { average: 0, hosts: 0, over_80: 0, over_90: 0, top: [] };
const numbers = (more: Partial<Numbers> = {}): Numbers => ({
    project: "Shop", names: false, at_ms: Date.now(), version: "v2.3.0", hosts: 4, online: 3, places: [], elsewhere: { hosts: 4, offline: 1, alerts: 0 },
    alerts: { open: 0, by_severity: {}, worst: [] }, usage: { cpu: NONE, memory: NONE, disk: NONE, hour: [] },
    ...more,
}) as Numbers;
const refusal = (code: string, status = 403) => new ApiError(status, JSON.stringify({ error: "no", code }));

/** In parts, as the effects of a part run at its end. */
async function pass(ms: number) {
    for (let left = ms; left >= 0; left -= 1000) await act(() => vi.advanceTimersByTimeAsync(Math.min(left, 1000)));
}
async function open(at = "/display#pdl_secret") {
    const router = createMemoryRouter([{ path: "/display", element: <Display /> }], { initialEntries: [at] });
    render(<RouterProvider router={router} />);
    await pass(0);
    return router;
}

describe("<Display>", () => {
    beforeEach(() => {
        vi.useFakeTimers({ now: NOON });
        vi.spyOn(Math, "random").mockReturnValue(0.5);
        api.readDisplay.mockReset().mockImplementation(async () => numbers());
        sessionStorage.clear();
        localStorage.clear();
    });
    afterEach(() => vi.useRealTimers());

    it("takes the secret out of the address and keeps it for the next start", async () => {
        const router = await open();
        expect(router.state.location.hash).toBe("");
        expect(screen.getByText("Shop")).toBeInTheDocument();
        sessionStorage.clear();
        await open("/display");
        expect(api.readDisplay).toHaveBeenLastCalledWith("pdl_secret");
    });

    it("says that the connection is lost, keeps the old numbers, and recovers", async () => {
        await open();
        // The page of a proxy, or a server that does not know the route yet.
        api.readDisplay.mockRejectedValue(refusal("not_found", 404));
        await pass(44_000);
        expect(screen.queryByRole("alert")).toBeNull();
        await pass(3_000);
        expect(screen.getByRole("alert")).toHaveTextContent(/12:00/);
        expect(screen.getByText("Shop")).toBeInTheDocument();
        api.readDisplay.mockImplementation(async () => numbers());
        await pass(20_000);
        expect(screen.queryByRole("alert")).toBeNull();
    });

    it("asks every 15 seconds, and less often the longer nobody answers", () => {
        expect([0, 45_000, 120_000, 3_600_000].map((silent) => askAgainIn(silent))).toEqual([15_000, 15_000, 30_000, 60_000]);
    });

    it("clears everything once the link has ended, and asks no more", async () => {
        await open();
        api.readDisplay.mockRejectedValue(refusal("display_ended"));
        await pass(16_000);
        expect(screen.queryByText("Shop")).toBeNull();
        expect(screen.getByText(/no longer has access/)).toBeInTheDocument();
        expect([sessionStorage.length, localStorage.length]).toEqual([0, 0]);
        api.readDisplay.mockClear();
        await pass(120_000);
        expect(api.readDisplay).not.toHaveBeenCalled();
    });

    it("loads itself again after an update, once the server gives the page, and not twice in ten minutes", async () => {
        const reload = vi.fn();
        vi.stubGlobal("location", { reload });
        const head = vi.fn(async () => ({ ok: false }));
        vi.stubGlobal("fetch", head);
        await open();
        api.readDisplay.mockImplementation(async () => numbers({ edition: "example.1" }));
        await pass(120_000);
        expect(head).toHaveBeenCalled();
        expect(reload).not.toHaveBeenCalled();
        head.mockResolvedValue({ ok: true });
        await pass(61_000);
        expect(reload).toHaveBeenCalledTimes(1);
        await pass(200_000);
        expect(reload).toHaveBeenCalledTimes(1);
        vi.unstubAllGlobals();
    });
});

describe("<Unattended>", () => {
    it("loads the page again when it shows nothing of its own", async () => {
        vi.useFakeTimers();
        const reload = vi.fn();
        vi.stubGlobal("location", { reload });
        vi.stubGlobal("fetch", async () => ({ ok: true }));
        const Broken = () => {
            throw new Error("broken");
        };
        const router = createMemoryRouter([{ path: "/", element: <Unattended />, children: [{ index: true, element: <Broken />, errorElement: "broken" }] }]);
        vi.spyOn(console, "error").mockImplementation(() => undefined);
        render(<RouterProvider router={router} />);
        await pass(59_000);
        expect(reload).not.toHaveBeenCalled();
        await pass(1_000);
        expect(reload).toHaveBeenCalledTimes(1);
        vi.unstubAllGlobals();
        vi.useRealTimers();
    });
});

describe("the views", () => {
    it("leaves out what says nothing", () => {
        expect(viewsOf(numbers())).toEqual(["hosts"]);
        const place = { id: 1, lat: 31, lon: 117, precision: "city", hosts: 1, online: 1, offline: 0, alerts: 0 };
        expect(viewsOf(numbers({ places: [place] as unknown as Numbers["places"], usage: { ...numbers().usage, cpu: { ...NONE, hosts: 1 } } }))).toEqual(["map", "usage"]);
    });

    it("breaks a course where nothing was recorded", () => {
        const hour = [0, 1, 2, 8, 9].map((minute) => ({ at_ms: minute * 60_000, cpu: 10 }));
        expect(lines(hour as Numbers["usage"]["hour"], "cpu").map((l) => l.split(" ").length)).toEqual([3, 2]);
        // The first minute of a new project.
        expect(lines([{ at_ms: 0, cpu: 10 }] as Numbers["usage"]["hour"], "cpu")).toHaveLength(1);
    });
});
