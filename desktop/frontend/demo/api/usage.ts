import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { hash } from "../world/random";
import { DAY, HOUR, MB, now } from "../world/time";
import { forecastsOf } from "./forecast";
import { HOST, type Routes, hostOf } from "./server";

/** The average and the highest over the time of a point. */
function over(read: (at: number) => number, at: number, step: number, h: Host, limit = Infinity): api.MetricsValue {
    const count = Math.max(1, Math.min(8, Math.floor(step / 60)));
    const samples = Array.from({ length: count }, (_, i) => Math.min(limit, read(at - (i * step) / count)));
    const max = Math.max(...samples) * (1 + 0.3 * hash(h.seed, at, 77));
    return { avg: samples.reduce((sum, n) => sum + n, 0) / samples.length, max: Math.min(limit, max) };
}

/** The curves of a host. They end where its pages and commands are now. */
export function usage(h: Host, since: number, until: number): api.HostMetrics {
    const step = [60, 300, HOUR, 2 * HOUR].find((s) => (until - since) / s < 500) ?? 2 * HOUR;
    const used = h.files.disks.map((disk) => ({ disk, now: h.files.used(disk) }));
    const last = Math.min(until, h.online ? now() : h.lastSeen());
    const traffic = h.processes().reduce((sum, p) => sum + p.cpu, 0) * 0.05 * MB;
    // The copy of a database goes to another host, a file server keeps its own.
    const copied = h.role.nightly && !h.role.nightly.failed ? 22 * MB : 0;
    const points: api.HostMetricsPoint[] = [];
    for (let at = Math.max(Math.ceil(since / step) * step, h.facts.bootedAt); at <= last; at += step) {
        // The last point is what is true at this moment.
        const time = at + step > last ? last : at;
        // The moment itself, or all of the time since the point before.
        const span = time === last ? 0 : step;
        const curve = (read: (t: number) => number, limit?: number) => over(read, time, span, h, limit);
        points.push({
            at: time,
            cpu: curve((t) => h.cpuPercent(t), 100),
            // Windows has no load average, and only Linux says who had to wait.
            ...(h.os !== "windows" && { load: curve((t) => h.load(1, t)) }),
            memory: curve((t) => (h.memoryUsed(t) / h.facts.memory) * 100, 100),
            swap: { avg: 0, max: 0 },
            receive: curve((t) => traffic * h.activity(t)),
            transmit: curve((t) => traffic * 2.4 * h.activity(t + 60) + copied * h.backingUp(t)),
            ...(h.linux && {
                cpu_pressure: curve((t) => Math.max(0, h.cpuPercent(t) - 45) / 9, 100),
                memory_pressure: { avg: 0, max: 0 },
                io_pressure: curve((t) => 0.2 + h.activity(t) / 2 + 26 * h.backingUp(t), 100),
            }),
            disks: Object.fromEntries(used.map(({ disk, now }) => [outside(disk.mountpoint), (h.files.usedAt(disk, time, now) / disk.total) * 100])),
        });
    }
    return { host_id: h.id, since, until, step_seconds: step, supported: true, recording: h.online, points, oom_kills: [], disk_forecasts: forecastsOf(h) };
}

export const usageRoutes: Routes = {
    [`GET ${HOST}/metrics`]: (c) => {
        const at = (name: string, otherwise: number) => Number(c.query.get(name)) || otherwise;
        return usage(hostOf(c), at("since", now() - DAY), at("until", now()));
    },
};
