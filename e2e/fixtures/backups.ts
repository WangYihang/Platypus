// The backup checks of a made-up project and how they went (#585).

import { RULES } from "./problems";

const HOUR = 3600;
const DAY = 24 * HOUR;
const MIB = 1024 ** 2;
const now = () => Math.floor(Date.now() / 1000);

interface Fields {
    name: string;
    path?: string;
    unit?: string;
    tag?: string;
    max_age_sec: number;
    min_size?: number;
    age_only?: boolean;
}
type Check = Fields & { id: string; updated_at_unix: number };

const HOSTS = [
    { host_id: "host-web", hostname: "web-fra-01", role: "web" },
    { host_id: "host-cache", hostname: "cache-fra-01", role: "cache" },
];

const dump = (ago: number, size: number) => ({ path: `/backup/db/shop-${ago / HOUR}h.sql.gz`, size, mtime_unix: now() - ago });

/** What a check found, by the check and the host. */
const results = (): Record<string, Record<string, object>> => ({
    dump: {
        "host-web": {
            state: "problem",
            result: {
                target: "/backup/db/*.sql.gz", problem: "backup_small", ...RULES.backup_small, matched: 14, usual_size: 840 * MIB, newest_unix: now() - 5 * HOUR,
                detail: "/backup/db/shop-5h.sql.gz of 2026-06-10 03:00 UTC has 2 MiB, the 5 before it about 840 MiB.",
                files: [dump(5 * HOUR, 2 * MIB), ...[29, 53, 77, 101, 125].map((h) => dump(h * HOUR, 840 * MIB))],
            },
        },
    },
    config: {
        "host-web": { state: "good", result: { target: "backup-etc.timer", newest_unix: now() - 9 * HOUR } },
        "host-cache": { state: "unchecked", result: { target: "backup-etc.timer", why: "no_services" } },
    },
});

export function fakeBackups({ role = "admin", empty = false }: { role?: string; empty?: boolean }) {
    let checks: Check[] = empty
        ? []
        : [
              { id: "config", name: "Configuration", unit: "backup-etc.timer", max_age_sec: 26 * HOUR, updated_at_unix: 1 },
              { id: "dump", name: "Database dump", path: "/backup/db/*.sql.gz", tag: "role=web", max_age_sec: 26 * HOUR, min_size: MIB, updated_at_unix: 1 },
          ];
    const hosts = (tag = "") => HOSTS.filter((h) => !tag || tag === `role=${h.role}`).map(({ host_id, hostname }) => ({ host_id, hostname }));
    const on = (check: string, host: string) => results()[check]?.[host] as { state?: string } | undefined;
    return {
        ofHost: (host: string) => ({
            host_id: host, collected: true, collected_at_unix: now() - HOUR / 2, incomplete: false, policy_mode: "full",
            backups: checks.filter((c) => hosts(c.tag).some((h) => h.host_id === host)).map((check) => ({ check, ...on(check.id, host) })),
        }),
        files: (check: string) => ({
            check: checks.find((c) => c.id === check),
            files: [2 * MIB, 840 * MIB, 838 * MIB].map((size, i) => ({ path: "/backup/db/shop.sql.gz", size, made_at_unix: now() - 5 * HOUR - i * DAY })),
        }),
        /** Answers a request under /inventory/. */
        project(method: string, path: string, params: URLSearchParams, body: unknown) {
            const [what, id, list] = path.split("/");
            if (what === "backup-check-preview") {
                const found = hosts(params.get("tag") ?? "");
                return { hosts_total: found.length, hosts: found };
            }
            if (list === "hosts") {
                const found = hosts(checks.find((c) => c.id === id)?.tag).map((h) => ({ ...h, ...on(id, h.host_id) }));
                return { hosts: found };
            }
            if (method === "DELETE") {
                checks = checks.filter((c) => c.id !== id);
                return {};
            }
            if (method !== "GET") {
                const saved = { ...(body as Fields), id: id ?? "new", updated_at_unix: now() };
                checks = [...checks.filter((c) => c.id !== id), saved];
                return saved;
            }
            return {
                checks: checks.map((c) => {
                    const states: Record<string, number> = {};
                    for (const h of hosts(c.tag)) {
                        const state = on(c.id, h.host_id)?.state ?? "none";
                        states[state] = (states[state] ?? 0) + 1;
                    }
                    return { ...c, hosts: hosts(c.tag).length, states };
                }),
                max_checks: 50,
                can_edit: role !== "viewer",
            };
        },
    };
}
