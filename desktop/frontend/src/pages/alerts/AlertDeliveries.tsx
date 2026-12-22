import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import InlineError from "@/components/InlineError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type AlertDelivery, getAlert, retryAlertDelivery } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { hasRole } from "@/lib/roles";
import { clockTime } from "@/lib/time";
import { useProjectRole } from "@/lib/useProjectRole";

const TONES = { pending: "neutral", sent: "success", failed: "danger" } as const;

function when(d: AlertDelivery) {
    if (d.state === "pending" && d.next_attempt_at_ms) {
        return `${d.attempts > 0 ? "next attempt" : "to be sent"} ${clockTime(Math.max(d.next_attempt_at_ms, Date.now()))}`;
    }
    return d.finished_at_ms ? clockTime(d.finished_at_ms) : undefined;
}

// AlertDeliveries is what the channels were told about an alert. It shows
// nothing for an alert that was sent nowhere.
export default function AlertDeliveries({ alertID }: { alertID: string }) {
    const project = useCurrentProject();
    const admin = hasRole(useProjectRole(project.id), "admin");
    const client = useQueryClient();
    const { data, error } = useQuery({ queryKey: qk.alert(project.id, alertID), queryFn: () => getAlert(project.id, alertID) });
    const retry = useMutation({
        mutationFn: (id: string) => retryAlertDelivery(project.id, id),
        onSuccess: () => toast.success("It is sent again within seconds"),
        onError: (e) => toast.error(`Could not send it again: ${humanizeError(e)}`),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(project.id) }),
    });
    if (error) return <InlineError error={error} what="Could not load what was sent" />;
    if (!data?.deliveries) return null;
    const total = data.deliveries_total ?? 0;
    return (
        <ul className="grid gap-1.5 text-sm" aria-label="Sent to channels">
            {data.deliveries.map((d) => (
                <li key={`${d.id} ${d.channel_id} ${d.event}`} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <Badge tone={TONES[d.state]}>{d.state}</Badge>
                    <span>
                        {d.event === "opened" ? "Alert" : "End of the alert"} to {d.channel_name}
                    </span>
                    <span className="text-text-secondary">{when(d)}</span>
                    {d.error && (
                        <span className={d.state === "failed" ? "text-danger" : "text-text-secondary"}>
                            {d.error} ({d.attempts} {d.attempts === 1 ? "attempt" : "attempts"})
                        </span>
                    )}
                    {admin && d.state === "failed" && (
                        <Button size="sm" variant="outline" loading={retry.isPending} onClick={() => d.id && retry.mutate(d.id)}>
                            Send again
                        </Button>
                    )}
                </li>
            ))}
            {total > data.deliveries.length && (
                <li className="text-text-secondary">
                    The last {data.deliveries.length} of {total}.
                </li>
            )}
        </ul>
    );
}
