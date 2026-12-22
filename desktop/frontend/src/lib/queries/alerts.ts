import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { type AlertsSummary, getAlertsSummary, listAlertChannels } from "@/lib/api";
import { type AlertsChangedPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";
import { severityTone, worstSeverity } from "@/lib/severity";

/** useLiveAlerts keeps all that is shown of a project's alerts current. */
export function useLiveAlerts(projectID: string | undefined) {
    const client = useQueryClient();
    useEffect(
        () =>
            onNotify(NotifyEvent.AlertsChanged, (data) => {
                const { project_id } = data as AlertsChangedPayload;
                if (project_id === projectID) void client.invalidateQueries({ queryKey: qk.alerts(project_id) });
            }),
        [client, projectID],
    );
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

/** The channels of a project, which only its admins may list. */
export function useAlertChannels(projectID: string) {
    return useQuery({ queryKey: qk.alertChannels(projectID), queryFn: () => listAlertChannels(projectID) });
}

/** alertsTone is the tone of open alerts: red only from high upwards. */
export function alertsTone(summary: AlertsSummary) {
    const tone = severityTone(worstSeverity(summary.by_severity) ?? "info");
    return tone === "critical" ? ("danger" as const) : tone;
}
