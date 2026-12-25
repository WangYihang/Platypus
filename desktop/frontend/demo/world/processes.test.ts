import { expect, it } from "vitest";

import "../worlds/shop/open";

import { DAY, now } from "./time";
import { fleet } from "./world";

const host = (name: string) => fleet.find((h) => h.facts.name === name)!;

it("gives the work to the workers of a server, and not to its master", () => {
    const [master, ...workers] = host("web-01").processes().filter((p) => p.name === "nginx");
    expect(master).toMatchObject({ user: "root", ppid: 1 });
    expect(master!.busy).toBeLessThan(0.1);
    expect(workers.map((w) => [w.user, w.ppid])).toEqual(Array.from({ length: 4 }, () => ["www-data", master!.pid]));
});

it("numbers processes by when they started, each one once", () => {
    for (const h of fleet) {
        const all = h.processes();
        expect(new Set(all.map((p) => p.pid)).size).toBe(all.length);
        if (h.os === "windows") expect(all.filter((p) => p.pid % 4 !== 0)).toEqual([]);
        const later = all.filter((p) => p.started - h.facts.bootedAt > DAY);
        const early = all.filter((p) => p.started - h.facts.bootedAt < 60);
        if (h.linux) for (const p of later) expect(p.pid).toBeGreaterThan(Math.max(...early.map((e) => e.pid)));
    }
});

it("leaves a shop of this size room at busy times", () => {
    const day = Array.from({ length: 96 }, (_, i) => host("web-01").cpuPercent(now() - i * 900));
    expect(Math.max(...day)).toBeLessThan(70);
});
