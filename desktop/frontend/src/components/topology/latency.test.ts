import { expect, it } from "vitest";

import { isQuick, latencyColor } from "./latency";

it("goes from colour to colour, and stays at both ends", () => {
    const at = (ms: number) => latencyColor(ms * 1e6).replaceAll("--color-latency-", "");
    expect([0, 49, 50, 150, 300, 400, 9000].map(at)).toEqual(["var(1)", "var(1)", "var(1)", "var(2)", "var(3)", "var(4)", "var(4)"]);
    expect(at(200)).toBe("color-mix(in oklab, var(3) 33%, var(2))");
    expect([isQuick(49e6), isQuick(50e6), isQuick(undefined)]).toEqual([true, false, true]);
});
