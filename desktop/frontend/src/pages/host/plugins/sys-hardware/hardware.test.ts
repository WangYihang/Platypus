import { describe, expect, it } from "vitest";

import type { AuthEvent } from "@/lib/api";

import { taints, toDevice, weaknesses } from "./parts";
import { pastBoots } from "./pastBoots";

describe("pastBoots", () => {
    const events = (...at: number[]) => ({ items: at.map((ts_us) => ({ ts_us }) as AuthEvent) });

    it("pairs each start with the shutdown before it", () => {
        expect(pastBoots(events(100, 50), events(90, 40))).toEqual([
            { ts_us: 100, shutdown_us: 90, unexpected: false },
            { ts_us: 50, shutdown_us: 40, unexpected: false },
        ]);
    });

    it("says that a shutdown is missing only where the logs would have it", () => {
        // 60 follows a start after the first known shutdown; what came before 20 is not known.
        const unexpected = pastBoots(events(100, 60, 40, 20), events(90, 30)).filter((b) => b.unexpected);
        expect(unexpected.map((b) => b.ts_us)).toEqual([60]);
        expect(pastBoots(events(100, 60), events()).some((b) => b.unexpected)).toBe(false);
    });

    it("counts a start once that two logs have", () => {
        const twice = { items: [{ ts_us: 5 }, { ts_us: 6, duplicate_of: "a" }] as AuthEvent[] };
        expect(pastBoots(twice, events())).toHaveLength(1);
    });
});

describe("parts", () => {
    it("reads the taint of the kernel", () => {
        expect(taints()).toEqual([]);
        expect(taints(1 + 2 ** 12 + 2 ** 40)).toEqual(["a proprietary module is loaded", "a module from outside the kernel is loaded"]);
    });

    it("puts open weaknesses first and leaves out those the processor does not have", () => {
        const states = { a: "Not affected", b: "Mitigation: PTI", c: "Vulnerable: No microcode" };
        const vulnerabilities = Object.entries(states).map(([name, state]) => ({ name, state }));
        expect(weaknesses({ vulnerabilities }).map((v) => [v.name, v.open])).toEqual([["c", true], ["b", false]]);
    });

    it("names a device by its numbers when the host has no names", () => {
        expect(toDevice({ type: "pci", pci: { address: "0000:00:01.0", vendor_id: "8086", device_id: "1593" } }).name).toBe("8086:1593");
        expect(toDevice({ type: "usb", usb: { address: "1-1", vendor: "ATEN", vendor_id: "0557" } })).toMatchObject({ bus: "USB", name: "ATEN" });
    });
});
