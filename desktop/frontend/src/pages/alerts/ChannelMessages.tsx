import LoadMoreButton from "@/components/LoadMoreButton";
import StateView from "@/components/StateView";
import { type ChannelDelivery, listChannelDeliveries } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { plural } from "@/pages/fleet/agentUpgrades";

import DeliveryRow from "./DeliveryRow";

function contents(d: ChannelDelivery): string {
    const parts = [
        d.opened > 0 && plural(d.opened, "new alert"),
        d.resolved > 0 && `${plural(d.resolved, "alert")} over`,
        d.hosts_offline > 0 && `${plural(d.hosts_offline, "host")} offline`,
        d.hosts_online > 0 && `${plural(d.hosts_online, "host")} online`,
        d.events > 0 && plural(d.events, "other event"),
    ].filter(Boolean);
    return parts.join(", ") || "Alerts that have been deleted since";
}

// ChannelMessages is what a channel was sent, the latest first. It is
// where a failed message about hosts is seen, which has no alert.
export default function ChannelMessages({ projectID, channelID }: { projectID: string; channelID: string }) {
    const page = usePagedList(qk.channelDeliveries(projectID, channelID), (cursor) => listChannelDeliveries(projectID, channelID, cursor));
    if (!page.items) return <StateView state="loading" what="messages" error={page.error} onRetry={page.refetch} />;
    if (page.items.length === 0) return <p className="text-sm text-text-secondary">No messages yet. Tests are not listed.</p>;
    return (
        <>
            <ul className="grid gap-1.5 text-sm" aria-label="Messages">
                {page.items.map((d) => (
                    <DeliveryRow key={d.id} delivery={d}>
                        {contents(d)}
                    </DeliveryRow>
                ))}
            </ul>
            {page.hasMore && <LoadMoreButton loading={page.loadingMore} onClick={page.loadMore} />}
        </>
    );
}
