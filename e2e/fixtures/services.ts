// The services of a made-up host that failed or keep restarting (#583).

import { RULES } from "./problems";

const MIN = 60;
const HOUR = 60 * MIN;
const now = () => Math.floor(Date.now() / 1000);

const failed = () => [
    {
        type: "service", name: "backup-db.service", load: "loaded", active: "failed", sub: "failed", result: "exit-code", restarts: 0, exit_code: 1,
        changed_at_unix: now() - 3 * HOUR, last_good_unix: now() - 27 * HOUR, flags: [{ flag: "service_failed", severity: "high" }],
    },
    {
        type: "service", name: "api-worker.service", load: "loaded", active: "activating", sub: "auto-restart", result: "oom-kill", restarts: 41, signal: 9,
        recent_restarts: [{ seen_at_unix: now() - 6 * MIN, count: 3 }, { seen_at_unix: now() - MIN, count: 2 }],
        looping_since_unix: now() - 50 * MIN, flags: [{ flag: "service_looping", severity: "medium" }],
    },
];

export function hostServices(collected: boolean) {
    return {
        host_id: "host-web", collected, collected_at_unix: collected ? now() - MIN : 0, incomplete: false, items_total: collected ? 87 : 0,
        types: collected ? { service: 71, timer: 16 } : {}, users: [], counts: {}, warnings: [], policy_mode: "full",
        findings: collected ? [{ check_id: "services.service_failed", severity: "high", ...RULES.service_failed }, { check_id: "services.service_looping", severity: "medium" }] : [],
    };
}

/** By name, as the server sends them. */
export const failedServices = () => ({ items: failed().sort((a, b) => a.name.localeCompare(b.name)), total: 2 });

export function serviceLog(unit: string) {
    const line = (ago: number, message: string) => ({ timestampUs: (now() - ago) * 1e6, priority: 3, unit, message, cursor: `s=${ago}` });
    // The journal sends the newest last, a plugin may not.
    return { entries: [line(3 * HOUR, `${unit}: Failed with result 'exit-code'.`), line(3 * HOUR + 1, "pg_dump: error: connection to server failed: password=[redacted]")] };
}
