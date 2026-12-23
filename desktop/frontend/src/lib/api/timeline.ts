import { authJSON } from "../auth";
import type { ActivityItem } from "./activities";
import { type PageOf, pagePath } from "./paging";
import type { Refine } from "./refine";
import type * as api from "./schema.gen";

// What happened on a host and to it, by time, from several sources (#468).

export type TimelineSourceName = api.TimelineSource["source"];

/** One event. Of change to activity it has the one of its source. */
export type TimelineEvent = Refine<api.TimelineRow, { activity?: ActivityItem }>;

export type TimelineSource = api.TimelineSource;

export type TimelinePage = Refine<PageOf<api.HostTimeline, "events">, { items: TimelineEvent[] }>;

export interface TimelineFilter {
    source?: readonly string[];
    severity?: readonly string[];
    // Of changes, and leaves only them.
    kind?: readonly string[];
    change?: readonly string[];
    user?: string;
    q?: string;
    // Unix seconds; until is not included.
    since?: number;
    until?: number;
}

export async function listHostTimeline(
    pid: string,
    hid: string,
    { source = [], severity = [], kind = [], change = [], ...filter }: TimelineFilter,
    cursor?: string,
): Promise<TimelinePage> {
    const params = new URLSearchParams();
    for (const [name, values] of Object.entries({ source, severity, kind, change })) for (const v of values) params.append(name, v);
    for (const [name, v] of Object.entries(filter)) if (v) params.set(name, String(v));
    const { events, ...page } = await authJSON<Omit<TimelinePage, "items"> & { events: TimelineEvent[] }>(
        pagePath(`/api/v1/projects/${pid}/hosts/${hid}/timeline?${params}`, { cursor }),
    );
    return { items: events, ...page };
}
