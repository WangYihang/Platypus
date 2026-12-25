import { keepPreviousData, useQueries } from "@tanstack/react-query";

import { type Alert, listAlerts, listHostPage } from "@/lib/api";
import { alertsTone } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import type { Tone } from "@/layout/theme";

import type { HostTab } from "./tabs";

export interface TabSigns {
    offline: boolean;
    alerts: number;
    tone: Tone;
}

// Events of the open project come at once; this is for those of the others.
const REFRESH_MS = 60_000;

const common = { refetchInterval: REFRESH_MS, placeholderData: keepPreviousData, meta: NOT_OF_PAGE };

/**
 * useTabSigns is what the tabs say of their hosts. It costs two requests a minute for each
 * project, however many tabs there are. Both lists begin with the newest: on a server with more
 * than a page of offline hosts, one that has been away for long may have no sign.
 */
export function useTabSigns(tabs: readonly HostTab[]): (id: string) => TabSigns {
    const projects = [...new Set(tabs.map((t) => t.projectID))];
    const offline = useQueries({
        queries: projects.map((id) => ({
            ...common,
            queryKey: qk.hostsAway(id),
            // The filter also finds those that wait for the server to be back.
            queryFn: async () => (await listHostPage(id, { status: ["offline"], sort: "last_seen", desc: true })).items.filter((h) => !h.waiting).map((h) => h.id),
        })),
        combine: (all) => new Set(all.flatMap((q) => q.data ?? [])),
    });
    const alerts = useQueries({
        queries: projects.map((id) => ({
            ...common,
            queryKey: qk.hostsWithAlerts(id),
            queryFn: async () => (await listAlerts(id, { state: ["open"] })).items,
        })),
        combine: (all) => Map.groupBy(all.flatMap((q): Alert[] => q.data ?? []), (a) => a.host_id),
    });
    return (id) => {
        const own = alerts.get(id) ?? [];
        return { offline: offline.has(id), alerts: own.length, tone: worst(own) };
    };
}

function worst(alerts: readonly Alert[]): Tone {
    const count: Record<string, number> = {};
    for (const a of alerts) count[a.severity] = (count[a.severity] ?? 0) + 1;
    return alertsTone(count);
}
