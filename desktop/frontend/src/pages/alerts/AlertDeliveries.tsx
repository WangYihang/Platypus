import { useQuery } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import { useCurrentProject } from "@/layout/ProjectShell";
import { ALL_PROJECTS, getAlert } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import DeliveryRow from "./DeliveryRow";
import { useT } from "@/i18n";

// AlertDeliveries is what the channels were told about an alert. It shows
// nothing for an alert that was sent nowhere.
export default function AlertDeliveries({ alertID }: { alertID: string }) {
    const t = useT();
    const project = useCurrentProject();
    const { data, error } = useQuery({ queryKey: qk.alert(project.id, alertID), queryFn: () => getAlert(project.id, alertID) });
    if (error) return <InlineError error={error} what={t("alerts:deliveries.failed")} />;
    if (!data?.deliveries) return null;
    const total = data.deliveries_total ?? 0;
    return (
        <ul className="grid gap-1.5 text-sm" aria-label={t("alerts:deliveries.title")}>
            {data.deliveries.map((d) => (
                <DeliveryRow key={`${d.id} ${d.channel_id} ${d.event}`} projectID={d.of_server ? ALL_PROJECTS : project.id} delivery={d}>
                    {t(`alerts:deliveries.${d.event}`, { channel: d.channel_name })}
                </DeliveryRow>
            ))}
            {total > data.deliveries.length && (
                <li className="text-text-secondary">
                    {t("alerts:deliveries.last", { n: data.deliveries.length, total })}
                </li>
            )}
        </ul>
    );
}
