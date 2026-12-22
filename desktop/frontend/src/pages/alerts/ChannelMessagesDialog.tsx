import LoadMoreButton from "@/components/LoadMoreButton";
import StateView from "@/components/StateView";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { type AlertChannel, type ChannelDelivery, listChannelDeliveries } from "@/lib/api";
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
    ].filter(Boolean);
    return parts.join(", ") || "Alerts that have been deleted since";
}

// ChannelMessagesDialog is what a channel was sent, the latest first. It
// is where a failed message about hosts is seen, which has no alert.
export default function ChannelMessagesDialog({
    projectID,
    channel,
    onClose,
}: {
    projectID: string;
    channel: AlertChannel;
    onClose: () => void;
}) {
    const page = usePagedList(qk.channelDeliveries(projectID, channel.id), (cursor) =>
        listChannelDeliveries(projectID, channel.id, cursor),
    );
    return (
        <Dialog open onOpenChange={(open) => !open && onClose()}>
            <DialogContent data-testid="channel-messages-dialog">
                <DialogHeader>
                    <DialogTitle>Messages to {channel.name}</DialogTitle>
                    <DialogDescription>The latest first. Tests are not listed.</DialogDescription>
                </DialogHeader>
                {!page.items ? (
                    <StateView state="loading" what="messages" error={page.error} onRetry={page.refetch} />
                ) : page.items.length === 0 ? (
                    <StateView state="empty" title="No messages yet" />
                ) : (
                    <ul className="grid gap-2 text-sm" aria-label="Messages">
                        {page.items.map((d) => (
                            <DeliveryRow key={d.id} delivery={d}>
                                {contents(d)}
                            </DeliveryRow>
                        ))}
                    </ul>
                )}
                {page.hasMore && <LoadMoreButton loading={page.loadingMore} onClick={page.loadMore} />}
            </DialogContent>
        </Dialog>
    );
}
