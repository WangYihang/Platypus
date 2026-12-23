import { useQuery } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import { useCurrentProject } from "@/layout/ProjectShell";
import { getAlert } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import DeliveryRow from "./DeliveryRow";

// AlertDeliveries is what the channels were told about an alert. It shows
// nothing for an alert that was sent nowhere.
export default function AlertDeliveries({ alertID }: { alertID: string }) {
    const project = useCurrentProject();
    const { data, error } = useQuery({ queryKey: qk.alert(project.id, alertID), queryFn: () => getAlert(project.id, alertID) });
    if (error) return <InlineError error={error} what="Could not load what was sent" />;
    if (!data?.deliveries) return null;
    const total = data.deliveries_total ?? 0;
    return (
        <ul className="grid gap-1.5 text-sm" aria-label="Sent to channels">
            {data.deliveries.map((d) => (
                <DeliveryRow key={`${d.id} ${d.channel_id} ${d.event}`} delivery={d}>
                    {d.event === "opened" ? "Alert" : "End of the alert"} to {d.channel_name}
                </DeliveryRow>
            ))}
            {total > data.deliveries.length && (
                <li className="text-text-secondary">
                    The last {data.deliveries.length} of {total}.
                </li>
            )}
        </ul>
    );
}
