import { WAIT } from "../answer";
import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";
import type { Refine } from "./refine";

// Single append-only `activities` table on the server backs both the
// live "what just happened" view and the compliance export. The legacy
// audit-export endpoint has been retired; use these entry points.

export type ActivityOutcome = api.ActivityView["outcome"];

export type ActivityItem = Refine<api.ActivityView, { meta?: Record<string, unknown> | string }>;

// High-level "where did this row come from" alias the activities page
// exposes as a segment control. Each value maps to one or more raw
// actor_type values on the server (see expandSourceAlias in
// handler_activities_v1.go).
export type ActivitySource = "human" | "agent" | "system";

export interface ListActivitiesOpts {
    from?: Date;
    to?: Date;
    category?: string[];
    action?: string[];
    actor?: string;
    actorType?: string[];
    sources?: ActivitySource[];
    outcome?: ActivityOutcome;
    sessionId?: string;
    // The id of the access token used.
    token?: string;
    targetType?: string;
    targetId?: string;
    q?: string;
    limit?: number;
    cursor?: string;
    includeGlobal?: boolean;
    includeTotal?: boolean;
}

export type ListActivitiesResponse = Refine<api.ListActivitiesResponse, { items: ActivityItem[] }>;

// Centralised so list + export hit the same query shape the backend expects.
function buildActivityParams(opts: ListActivitiesOpts): URLSearchParams {
    const p = new URLSearchParams();
    const texts = {
        actor: opts.actor,
        outcome: opts.outcome,
        session_id: opts.sessionId,
        token: opts.token,
        target_type: opts.targetType,
        target_id: opts.targetId,
        q: opts.q,
        cursor: opts.cursor,
    };
    for (const [name, value] of Object.entries(texts)) if (value) p.set(name, value);
    if (opts.from) p.set("from", opts.from.toISOString());
    if (opts.to) p.set("to", opts.to.toISOString());
    if (opts.category && opts.category.length) p.set("category", opts.category.join(","));
    if (opts.action) {
        for (const a of opts.action) p.append("action", a);
    }
    if (opts.actorType && opts.actorType.length) p.set("actor_type", opts.actorType.join(","));
    if (opts.sources && opts.sources.length) p.set("source", opts.sources.join(","));
    if (opts.limit) p.set("limit", String(opts.limit));
    if (opts.includeGlobal) p.set("include_global", "true");
    if (opts.includeTotal) p.set("include_total", "true");
    return p;
}

export async function listProjectActivities(
    pid: string,
    opts: ListActivitiesOpts = {},
): Promise<ListActivitiesResponse> {
    const qs = buildActivityParams(opts).toString();
    const path = `/api/v1/projects/${pid}/activities${qs ? "?" + qs : ""}`;
    return authJSON<ListActivitiesResponse>(path);
}

/** The activity of the server itself, not of its projects. */
export async function listServerActivities(opts: ListActivitiesOpts = {}): Promise<ListActivitiesResponse> {
    const p = buildActivityParams(opts);
    p.set("scope", "global");
    return authJSON<ListActivitiesResponse>(`/api/v1/activities?${p.toString()}`);
}

/** One entry of it, undefined when it is not there (any more). */
export async function getServerActivity(id: string): Promise<ActivityItem | undefined> {
    const j = await authJSON<ListActivitiesResponse>(`/api/v1/activities?${new URLSearchParams({ scope: "global", id }).toString()}`);
    return j.items[0];
}

export async function exportProjectActivitiesBlob(
    pid: string,
    opts: ListActivitiesOpts & { format?: "jsonl" | "csv" } = {},
): Promise<Blob> {
    const p = buildActivityParams(opts);
    p.set("format", opts.format ?? "jsonl");
    const r = await authFetch(`/api/v1/projects/${pid}/activities/export?${p.toString()}`, { waitMs: WAIT.none });
    return r.blob();
}
