import { describe, expect, it } from "vitest";

import { SERVER, type TreeHost } from "./hostTree";
import { busyOf, rateText, trafficOver, trafficText } from "./quality";

const KIB = 1024;

describe("busyOf", () => {
    it.each([
        ["nothing known", undefined, "quiet"],
        ["a terminal that redraws its screen", { to_host: 200, from_host: 12 * KIB }, "quiet"],
        ["a collection", { to_host: KIB, from_host: 60 * KIB }, "some"],
        ["a file over a fast line", { to_host: 9 * KIB ** 2, from_host: KIB }, "most"],
        ["a file over a line of 2 Mbit/s", { to_host: 230 * KIB, from_host: 2 * KIB }, "much"],
        ["both directions together", { to_host: 70 * KIB, from_host: 70 * KIB }, "much"],
    ])("%s", (_, traffic, busy) => {
        expect(busyOf(traffic)).toBe(busy);
        expect(trafficText(traffic) === undefined).toBe(busy === "quiet");
    });
});

it("writes a rate short", () => {
    expect([1024, 9.44 * KIB ** 2, 311.7 * KIB, 12 * KIB ** 2, 1000 * KIB].map(rateText)).toEqual(["1 KiB/s", "9.4 MiB/s", "311 KiB/s", "12 MiB/s", "1000 KiB/s"]);
});

it("adds to a line what goes on to the hosts behind it", () => {
    const hosts = [["gw", SERVER], ["db", "gw"], ["app", "db"]].map(([id, parent]) => ({ id, parent }) as TreeHost);
    const over = trafficOver({ hosts }, new Map([["gw", { to_host: 1, from_host: 0 }], ["app", { to_host: 10, from_host: 5 }], ["gone", { to_host: 99, from_host: 0 }]]));
    expect([...over]).toEqual([["gw", { to_host: 11, from_host: 5 }], ["app", { to_host: 10, from_host: 5 }], ["db", { to_host: 10, from_host: 5 }]]);
});
