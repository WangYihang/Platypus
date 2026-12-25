import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

import "../worlds/shop/open";

// A Tuesday, 11:20 in Amsterdam, before anything reads the clock.
const OPENED = vi.hoisted(() => {
    const at = Date.UTC(2026, 2, 3, 10, 20) / 1000;
    vi.useFakeTimers({ now: at * 1000, toFake: ["Date"] });
    return at;
});

import { usage } from "../api/usage";
import { raised } from "../api/alert_rules";
import type { Host } from "./host";
import { catchUp, dropIns } from "./live";
import { textOf } from "./files";
import { HOUR, MINUTE } from "./time";
import { fleet, newFleet } from "./world";

const named = (hosts: Host[], name: string) => hosts.find((h) => h.facts.name === name)!;
const accessLog = (h: Host) => {
    const file = h.files.file("/var/log/nginx/access.log");
    return textOf(file);
};
const everything = (hosts: Host[]) => hosts.map((h) => [h.journal, h.visits, h.failures, h.containers.map((c) => c.log)]);

describe("while the page is open", () => {
    beforeAll(() => void vi.setSystemTime(OPENED * 1000));
    afterAll(() => void vi.useRealTimers());

    it("writes the same logs, however often somebody looks", () => {
        const [once, often] = [newFleet(), newFleet()];
        catchUp(once, OPENED + HOUR / 2);
        for (let at = OPENED; at <= OPENED + HOUR / 2; at += 41) catchUp(often, at);
        catchUp(often, OPENED + HOUR / 2);
        expect(everything(often)).toEqual(everything(once));
        expect(accessLog(named(often, "web-01"))).toBe(accessLog(named(once, "web-01")));
    });
    it("is quiet where a service is stopped", () => {
        const web = named(newFleet(), "web-01");
        web.stop(web.service("nginx")!);
        const before = accessLog(web);
        catchUp([web], OPENED + 10 * MINUTE);
        expect(accessLog(web)).toBe(before);
        expect(web.containers[0]!.log!.at(-1)!.at).toBeGreaterThan(OPENED + 9 * MINUTE);
    });
    it("has the same numbers for the curve, the processes and the terminal", () => {
        const web = named(fleet, "web-01");
        const cpu = (at: number) => {
            vi.setSystemTime(at * 1000);
            const together = 0.8 + web.processes().reduce((sum, p) => sum + p.busy, 0) / web.facts.cores;
            const { points } = usage(web, at - HOUR, at);
            expect(points.at(-1)!.cpu!.avg).toBeCloseTo(together);
            return together;
        };
        const seen = [0, 5, 60, 125].map((s) => cpu(OPENED + s).toFixed(1));
        expect(new Set(seen).size).toBe(4);
    });
    it("raises no alert by itself", () => {
        const names = () => raised("office").map((r) => `${r.host.facts.name} ${r.rule.kind}`).sort();
        vi.setSystemTime(OPENED * 1000);
        const before = names();
        for (let hour = 1; hour <= 12; hour++) {
            vi.setSystemTime((OPENED + hour * HOUR) * 1000);
            catchUp(fleet, OPENED + hour * HOUR);
            expect(names()).toEqual(before);
        }
    });
    it("has colleagues who come more often while the office works", () => {
        const project = fleet[0]!.project;
        const [day, night] = [0, 12].map((h) => dropIns(project, OPENED + h * HOUR, OPENED + (h + 6) * HOUR).length);
        expect(day!).toBeGreaterThan(night!);
        expect(night!).toBeGreaterThan(0);
    });
});
