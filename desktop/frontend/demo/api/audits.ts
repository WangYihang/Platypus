// What an agent collects as a list of items of which some are flagged: services, files
// with credentials, network security and others. All of them have the same three routes.

import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { now } from "../world/time";
import { type Found, bySeverity, countSeverities, finding } from "./findings";
import { lets, page } from "./pages";
import { HOST, type Routes, hostOf, liveHost } from "./server";

const refreshed = new Map<string, number>();

/** What is stored of a host is as new as its last word. */
export const collectedAt = (h: Host) => Math.max(h.lastSeen() - 30 - (h.seed * 173) % 1500, refreshed.get(h.id) ?? 0);

export const collectNow = (h: Host) => void refreshed.set(h.id, now());

/** The same routes, of which those that collect again need the host, and move the time. */
export function collecting(routes: Routes): Routes {
    const again = Object.entries(routes).filter(([route]) => route.startsWith(`POST ${HOST}/`) && route.endsWith("/refresh"));
    return { ...routes, ...Object.fromEntries(again.map(([route, answer]): [string, Routes[string]] => [route, (c) => {
        collectNow(liveHost(c));
        return answer(c);
    }])) };
}
export const collected = (h: Host) => ({ host_id: h.id, collected: true, collected_at_unix: collectedAt(h), incomplete: false });

interface Item {
    flags?: api.AuditFlag[];
    user?: string;
}

export interface Audit<T extends Item> {
    /** The part of the ids of its findings before the dot. */
    name: string;
    path: string;
    list: string;
    items: (h: Host) => T[];
    type: (item: T) => string;
    /** Where a flagged item is, for the finding. */
    evidence: (item: T) => string;
    counts?: Record<string, number>;
}

/** One finding for each flag, with all the places that have it. */
export function foundBy<T extends Item>({ name, items, evidence }: Audit<T>, h: Host): Found[] {
    const flagged = items(h).flatMap((item) => (item.flags ?? []).map((f) => ({ ...f, at: evidence(item) })));
    return [...Map.groupBy(flagged, (f) => f.flag)].map(([flag, all]) => ({ id: `${name}.${flag}`, severity: all[0]!.severity, evidence: all.map((f) => f.at).filter(Boolean).join(", ") })).sort(bySeverity);
}

export function auditRoutes<T extends Item>(audit: Audit<T>): Routes {
    const { items, type } = audit;
    const base = `${HOST}/${audit.path}`;
    return {
        [`GET ${base}`]: async (c): Promise<api.HostAudit> => {
            const h = hostOf(c);
            const all = items(h);
            const types = Object.fromEntries([...Map.groupBy(all, type)].map(([t, of]) => [t, of.length]));
            const users = [...new Set(all.flatMap((i) => i.user || []))].sort();
            return { ...collected(h), project_id: h.project.id, policy_mode: "full", items_total: all.length, types, users, warnings: [], counts: audit.counts ?? {}, findings: await Promise.all(foundBy(audit, h).map(finding)) };
        },
        [`GET ${base}/${audit.list}`]: (c) => {
            const { query } = c;
            const q = (query.get("q") ?? "").toLowerCase();
            const wanted = (i: T) =>
                JSON.stringify(i).toLowerCase().includes(q) && lets(query, "type", type(i)) && lets(query, "user", i.user) && lets(query, "flag", ...(i.flags ?? []).map((f) => f.flag)) && (!query.has("flagged") || !!i.flags?.length);
            return { ...collected(hostOf(c)), ...page(items(hostOf(c)).filter(wanted), query), redaction: "none" };
        },
        [`POST ${base}/refresh`]: (c): api.AuditRefreshed => ({ ...collected(hostOf(c)), items: items(hostOf(c)).length, findings: countSeverities(foundBy(audit, hostOf(c))) }),
    };
}
