import { type QueryClient, useQuery } from "@tanstack/react-query";

import { ALL_PROJECTS, type AlertsSummary, getAlertsSummary, listAlertChannels, listAlertMutes, listAlertRules } from "@/lib/api";
import { muteState } from "@/lib/mutes";
import { NotifyEvent } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";
import { severityTone, worstSeverity } from "@/lib/severity";

import { useLiveQueries } from "./live";

const reloadAlerts = (client: QueryClient, projectID: string) =>
    Promise.all([qk.alerts(projectID), qk.hostPlaces(projectID)].map((queryKey) => client.invalidateQueries({ queryKey })));

/** useLiveAlerts keeps all that is shown of a project's alerts current. */
export function useLiveAlerts(projectID: string | undefined) {
    useLiveQueries(NotifyEvent.AlertsChanged, projectID, reloadAlerts);
}

/** The open alerts, counted by the server over what the caller may see. */
export function useAlertsSummary(projectID: string | undefined) {
    return useQuery({
        queryKey: qk.alertsSummary(projectID ?? ""),
        queryFn: () => getAlertsSummary(projectID as string),
        enabled: !!projectID,
        // Events say when it changes; this is for a missed one.
        refetchInterval: 60_000,
    });
}

/** The channels of a project, which only its admins may list, or of the server. */
export function useAlertChannels(projectID: string) {
    return useQuery({
        queryKey: qk.alertChannels(projectID),
        queryFn: () => listAlertChannels(projectID),
        // No event tells of the messages of the server.
        refetchInterval: projectID === ALL_PROJECTS && 30_000,
    });
}

export function useAlertRules(projectID: string) {
    return useQuery({ queryKey: qk.alertRules(projectID), queryFn: () => listAlertRules(projectID) });
}

/** The mutes that hold messages back now, of the project or for one host, and whether there are more. */
export function useRunningMutes(projectID: string, hostID?: string) {
    const query = { current: true, host_id: hostID };
    return useQuery({
        queryKey: qk.alertMutes(projectID, query),
        queryFn: () => listAlertMutes(projectID, query),
        // No event says that one begins or ends by itself.
        refetchInterval: 60_000,
        select: ({ items, next_cursor }) => ({ mutes: items.filter((m) => muteState(m) === "running"), more: !!next_cursor }),
    });
}

/** alertsTone is the tone of open alerts: red only from high upwards. */
export function alertsTone(bySeverity: AlertsSummary["by_severity"]) {
    const tone = severityTone(worstSeverity(bySeverity) ?? "info");
    return tone === "critical" ? ("danger" as const) : tone;
}
