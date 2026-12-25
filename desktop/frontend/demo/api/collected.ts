import type * as api from "@/lib/api/schema.gen";

import type { Host, Service } from "../world/host";
import { HOUR } from "../world/time";
import { type Audit, auditRoutes } from "./audits";
import { listeners } from "./listeners";
import { HOST, type Routes, liveHost } from "./server";

export const failedServices = (h: Host) => h.services.filter((s) => s.state === "failed");

const service = (s: Service): api.Service => ({
    type: "service", name: s.name, load: "loaded", active: s.state, sub: { active: "running", inactive: "dead", failed: "failed" }[s.state], changed_at_unix: s.since, exit_code: s.exitCode,
    ...(s.state === "failed" && { result: "exit-code", last_good_unix: s.since - 24 * HOUR, flags: [{ flag: "service_failed", severity: "high" as const }] }),
});

export const services: Audit<api.Service> = { name: "services", path: "services", list: "items", items: (h) => h.services.map(service), type: (s) => s.type, evidence: (s) => s.name };

function hostListeners(h: Host): api.HostListeners {
    const all = listeners(h);
    return { host_id: h.id, listeners: all, total: all.length, owners_supported: true, unreadable_processes: 0, redaction: "policy" };
}

export const collectedRoutes: Routes = {
    ...auditRoutes(services),
    [`GET ${HOST}/listeners`]: (c) => hostListeners(liveHost(c)),
};
