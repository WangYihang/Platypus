import { useState } from "react";
import { ArchiveRestore } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import LoadMoreButton from "@/components/LoadMoreButton";
import { usePagedList } from "@/lib/queries/paged";
import Mono from "../../components/Mono";
import RefreshButton from "../../components/RefreshButton";
import { useCurrentProject } from "../../layout/ProjectShell";
import { palette } from "../../layout/theme";
import { Host, listArchivedHosts, restoreHost } from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import { Button } from "@/components/ui/button";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import StateView from "@/components/StateView";
import { PageBody } from "@/components/PageShell";
import InlineError from "@/components/InlineError";
import Card from "@/components/Card";
import Toolbar from "@/components/Toolbar";

// ArchivedHostsPage lists the project's archived hosts and offers the
// one action that matters here: putting one back.
//
// Archiving is a soft delete — the row keeps its recordings, security
// scans and config audits — so this page is the other half of that
// promise. Without somewhere to see archived rows, "reversible" is
// only true in the database.
//
// Note that a host whose agent re-enrols un-archives itself, so rows
// that linger here are machines that are genuinely gone or offline.
export default function ArchivedHostsPage() {
    const project = useCurrentProject();
    const qc = useQueryClient();
    const [restoring, setRestoring] = useState<string | null>(null);

    // Paged on the server (#518): a page at a time, "Load more" for the
    // next one.
    const { items: hosts, error, isFetching, refetch, hasMore, loadingMore, loadMore } = usePagedList(
        qk.archivedHosts(project.id),
        (cursor) => listArchivedHosts(project.id, cursor),
    );

    const restoreMu = useMutation({
        mutationFn: (hid: string) => restoreHost(project.id, hid),
        onMutate: (hid) => setRestoring(hid),
        onSettled: () => setRestoring(null),
        onSuccess: () => {
            toast.success("Host restored");
            void qc.invalidateQueries({ queryKey: qk.archivedHosts(project.id) });
            void qc.invalidateQueries({ queryKey: qk.hosts(project.id) });
        },
        onError: (e) => toast.error(humanizeError(e)),
    });

    if (!hosts) {
        return <StateView state="loading" what="archived hosts" error={error} onRetry={refetch} />;
    }

    return (
        <PageBody>
            <Toolbar
                left={
                    <span className="text-xs text-text-muted" data-testid="archived-hosts-count">
                        {hosts.length}
                        {hasMore ? "+" : ""} archived {hosts.length === 1 && !hasMore ? "host" : "hosts"}
                    </span>
                }
                right={                <RefreshButton loading={isFetching} onClick={() => void refetch()} />}
            />
            <InlineError error={error} onRetry={refetch} />

            {hosts.length === 0 ? (
                <StateView state="empty"
                    title="Nothing archived"
                    description="Archived hosts drop out of the fleet list but keep their recordings, scans and audit history. Archive one from its host page and it will show up here."
                />
            ) : (
                <Card flush>
                    <Table data-testid="archived-hosts-table">
                        <TableHeader>
                            <TableRow>
                                <TableHead>Host</TableHead>
                                <TableHead>OS</TableHead>
                                <TableHead>Archived</TableHead>
                                <TableHead>Reason</TableHead>
                                <TableHead />
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {hosts.map((h: Host) => (
                                <TableRow key={h.id}>
                                    <TableCell>
                                        <Mono>{h.hostname || h.id}</Mono>
                                    </TableCell>
                                    <TableCell>{h.os || "—"}</TableCell>
                                    <TableCell>
                                        {h.archived_at
                                            ? new Date(h.archived_at).toLocaleString()
                                            : "—"}
                                    </TableCell>
                                    <TableCell style={{ color: palette.textMuted }}>
                                        {h.archived_reason || "—"}
                                    </TableCell>
                                    <TableCell style={{ textAlign: "right" }}>
                                        <Button
                                            size="sm"
                                            variant="outline"
                                            loading={restoring === h.id}
                                            onClick={() => restoreMu.mutate(h.id)}
                                            aria-label={`Restore ${h.hostname || h.id}`}
                                        >
                                            <ArchiveRestore className="size-3.5" />
                                            Restore
                                        </Button>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                    {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} />}
                </Card>
            )}
        </PageBody>
    );
}
