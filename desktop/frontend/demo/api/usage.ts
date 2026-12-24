import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { hash } from "../world/random";
import { DAY, HOUR, MB, now } from "../world/time";
import { HOST, type Routes, hostOf } from "./server";

const value = (avg: number, h: Host, at: number, limit = Infinity): api.MetricsValue => ({ avg, max: Math.min(limit, avg * (1 + 0.3 * hash(h.seed, at, 77))) });

/** The curves of a host. They end where its pages and commands are now. */
export function usage(h: Host, since: number, until: number): api.HostMetrics {
    const step = [60, 300, HOUR, 2 * HOUR].find((s) => (until - since) / s < 500) ?? 2 * HOUR;
    const used = h.files.disks.map((disk) => ({ disk, now: h.files.used(disk) }));
    const last = Math.min(until, h.lastSeen());
    const traffic = h.processes().reduce((sum, p) => sum + p.cpu, 0) * 0.02 * MB;
    const points: api.HostMetricsPoint[] = [];
    for (let at = Math.max(Math.ceil(since / step) * step, h.facts.bootedAt); at <= last; at += step) {
        // The last point is what is true at this moment.
        const time = at + step > last ? last : at;
        const cpu = h.cpuPercent(time);
        points.push({
            at: time, cpu: value(cpu, h, at, 100), load: value(h.load(time), h, at), memory: value((h.memoryUsed(time) / h.facts.memory) * 100, h, at + 1, 100),
            swap: { avg: 0, max: 0 }, receive: value(traffic * h.activity(time), h, at + 2), transmit: value(traffic * 2.4 * h.activity(time + 60), h, at + 3),
            cpu_pressure: value(Math.max(0, cpu - 45) / 9, h, at + 4, 100), memory_pressure: { avg: 0, max: 0 }, io_pressure: value(0.3 + h.activity(time) / 2, h, at + 5, 100),
            disks: Object.fromEntries(used.map(({ disk, now }) => [disk.mountpoint, (h.files.usedAt(disk, time, now) / disk.total) * 100])),
        });
    }
    return { host_id: h.id, since, until, step_seconds: step, supported: true, recording: h.online, points, oom_kills: [] };
}

export const usageRoutes: Routes = {
    [`GET ${HOST}/metrics`]: (c) => {
        const at = (name: string, otherwise: number) => Number(c.query.get(name)) || otherwise;
        return usage(hostOf(c), at("since", now() - DAY), at("until", now()));
    },
};
