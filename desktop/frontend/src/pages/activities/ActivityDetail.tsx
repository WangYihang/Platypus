import DataList, { type DataListItem } from "@/components/DataList";
import Mono from "@/components/Mono";
import type { ActivityItem } from "@/lib/api";

import { useCoalescedDetailRows } from "./CoalescedBadge";
import CommandText from "./CommandText";
import { locale, useT } from "@/i18n";
import { personName } from "@/lib/personName";

// ActivityDetail is the rest of an event's record, beneath its row. withAction adds
// the action where the row has words for it.
export default function ActivityDetail({ item, withAction }: { item: ActivityItem; withAction?: boolean }) {
    const t = useT();
    const mono = (label: string, value?: string | null): DataListItem[] =>
        value ? [{ label, value: <Mono>{value}</Mono> }] : [];
    const { meta } = item;
    return (
        <div className="grid gap-4">
            <DataList
                items={[
                    { label: t("activities:column.when"), value: new Date(item.at).toLocaleString(locale()) },
                    ...useCoalescedDetailRows(item),
                    ...(withAction ? mono(t("activities:column.action"), item.action) : []),
                    { label: t("activities:column.actor"), value: personName(t, item.actor_name) },
                    ...(item.actor_name === item.actor_user ? [] : mono(t("activities:detail.actorId"), item.actor_user)),
                    ...mono(t("activities:column.token"), item.actor_token_id),
                    ...mono(t("activities:detail.error"), item.error),
                    ...mono(t("activities:detail.targetType"), item.target_type),
                    ...mono(t("activities:column.target"), item.target_label || item.target_id),
                    ...mono(t("activities:column.ip"), item.actor_ip),
                    ...(item.actor_ua ? [{ label: t("activities:detail.client"), value: item.actor_ua }] : []),
                    ...mono(t("activities:detail.session"), item.session_id),
                    ...mono(t("activities:detail.requestId"), item.request_id),
                    ...mono(t("activities:column.project"), item.project_id),
                ]}
            />
            <CommandText item={item} />
            {meta && (
                <pre
                    aria-label={t("activities:detail.meta")}
                    className="max-h-96 overflow-auto rounded border border-border bg-surface p-4 text-xs text-text-primary"
                >
                    {typeof meta === "string" ? meta : JSON.stringify(meta, null, 2)}
                </pre>
            )}
        </div>
    );
}
