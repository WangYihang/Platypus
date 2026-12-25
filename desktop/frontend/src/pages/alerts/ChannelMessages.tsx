import LoadMoreButton from "@/components/LoadMoreButton";
import StateView from "@/components/StateView";
import { type ChannelDelivery, listChannelDeliveries } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";

import DeliveryRow from "./DeliveryRow";
import { t, useT } from "@/i18n";

function contents(d: ChannelDelivery): string {
    if (d.weekly_summary) return t("alerts:message.weeklySummary");
    const parts = [
        d.opened > 0 && t("alerts:message.opened", { count: d.opened }),
        d.resolved > 0 && t("alerts:message.resolved", { count: d.resolved }),
        d.taken > 0 && t("alerts:message.taken", { count: d.taken }),
        d.released > 0 && t("alerts:message.released", { count: d.released }),
        d.hosts_offline > 0 && t("alerts:message.offline", { count: d.hosts_offline }),
        d.hosts_online > 0 && t("alerts:message.online", { count: d.hosts_online }),
        d.events > 0 && t("alerts:message.events", { count: d.events }),
    ].filter(Boolean);
    return parts.join(t("common:comma")) || t("alerts:message.deleted");
}

// ChannelMessages is what a channel was sent, the latest first. It is
// where a failed message about hosts is seen, which has no alert.
export default function ChannelMessages({ projectID, channelID }: { projectID: string; channelID: string }) {
    const t = useT();
    const page = usePagedList(qk.channelDeliveries(projectID, channelID), (cursor) => listChannelDeliveries(projectID, channelID, cursor));
    if (!page.items) return <StateView state="loading" what={t("alerts:message.these")} error={page.error} onRetry={page.refetch} />;
    if (page.items.length === 0) return <p className="text-sm text-text-secondary">{t("alerts:message.none")}</p>;
    return (
        <>
            <ul className="grid gap-1.5 text-sm" aria-label={t("alerts:message.list")}>
                {page.items.map((d) => (
                    <DeliveryRow key={d.id} projectID={projectID} delivery={d}>
                        {contents(d)}
                    </DeliveryRow>
                ))}
            </ul>
            {page.hasMore && <LoadMoreButton loading={page.loadingMore} onClick={page.loadMore} />}
        </>
    );
}
