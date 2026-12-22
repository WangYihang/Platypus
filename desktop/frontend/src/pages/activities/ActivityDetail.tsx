import DataList, { type DataListItem } from "@/components/DataList";
import Mono from "@/components/Mono";
import type { ActivityItem } from "@/lib/api";

import { useCoalescedDetailRows } from "./CoalescedBadge";

// ActivityDetail is the rest of an event's record, beneath its row.
export default function ActivityDetail({ item }: { item: ActivityItem }) {
    const mono = (label: string, value?: string | null): DataListItem[] =>
        value ? [{ label, value: <Mono>{value}</Mono> }] : [];
    const { meta } = item;
    return (
        <div className="grid gap-4">
            <DataList
                items={[
                    { label: "When", value: new Date(item.at).toLocaleString() },
                    ...useCoalescedDetailRows(item),
                    { label: "Actor", value: item.actor_name },
                    ...(item.actor_name === item.actor_user ? [] : mono("Actor ID", item.actor_user)),
                    ...mono("Token", item.actor_token_id),
                    ...mono("Error", item.error),
                    ...mono("Target type", item.target_type),
                    ...mono("Target", item.target_label || item.target_id),
                    ...mono("IP address", item.actor_ip),
                    ...(item.actor_ua ? [{ label: "Client", value: item.actor_ua }] : []),
                    ...mono("Session", item.session_id),
                    ...mono("Request ID", item.request_id),
                    ...mono("Project", item.project_id),
                ]}
            />
            {meta && (
                <pre
                    aria-label="Meta"
                    className="max-h-96 overflow-auto rounded border border-border bg-surface p-4 text-xs text-text-primary"
                >
                    {typeof meta === "string" ? meta : JSON.stringify(meta, null, 2)}
                </pre>
            )}
        </div>
    );
}
