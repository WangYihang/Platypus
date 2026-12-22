import { useCallback, useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useCurrentProject } from "@/layout/ProjectShell";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import Card from "../../../components/Card";
import LoadMoreButton from "@/components/LoadMoreButton";
import { usePagedList } from "@/lib/queries/paged";
import Mono from "../../../components/Mono";
import RefreshButton from "../../../components/RefreshButton";
import Toolbar from "../../../components/Toolbar";
import {
    InstallArtifactListItem,
    IssueInstallResponse,
    listInstallArtifacts,
    revokeInstallArtifact,
} from "../../../lib/api";
import { fromNow } from "../../../lib/time";
import { Button } from "@/components/ui/button";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import StatusBadge from "../StatusBadge";
import IssueInstallDialog from "./IssueInstallDialog";
import IssuedInstallDialog from "./IssuedInstallDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import { isForbidden } from "@/lib/deniedPermission";

// InstallPanel is the management view for issued install commands —
// `curl ... | sh` links an admin can hand out to hosts so they can
// self-bootstrap. Links are one-shot by default and can allow multiple
// fetches via max_uses. Lists active (or all) artifacts with an inline
// revoke control; "Generate install command" opens the issue dialog
// and on success pops the result dialog with the copyable command.
export default function InstallPanel() {
    const { id: projectID, slug: projectSlug } = useCurrentProject();
    const queryClient = useQueryClient();
    const [filter, setFilter] = useState<"active" | "all">("active");
    const [issueOpen, setIssueOpen] = useState(false);
    const [lastIssued, setLastIssued] = useState<IssueInstallResponse | null>(null);
    const [pendingRevoke, setPendingRevoke] =
        useState<InstallArtifactListItem | null>(null);

    // See PATPanel: stable identity for the useCallback below.
    const installArtifactsKey = useMemo(
        () => ["installArtifacts", projectID, filter] as const,
        [projectID, filter],
    );
    // Paged on the server (#518): a page at a time, "Load more" for
    // the next one.
    const {
        items: rows,
        error,
        isFetching: loading,
        hasMore,
        loadingMore,
        loadMore,
    } = usePagedList(installArtifactsKey, (cursor) => listInstallArtifacts(projectID, filter === "all", { cursor }));
    const refresh = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: installArtifactsKey });
    }, [queryClient, installArtifactsKey]);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeInstallArtifact(projectID, pendingRevoke.download_id);
        toast.success("Install link revoked");
        refresh();
    }

    return (
        <>
            <Toolbar
                left={
                    <ToggleGroup
                        type="single"
                        variant="outline"
                        size="sm"
                        value={filter}
                        onValueChange={(v) => {
                            if (v) setFilter(v as "active" | "all");
                        }}
                    >
                        <ToggleGroupItem value="active">Active</ToggleGroupItem>
                        <ToggleGroupItem value="all">All</ToggleGroupItem>
                    </ToggleGroup>
                }
                right={
                    <>
                        <RefreshButton loading={loading} onClick={refresh} />
                        {!isForbidden(error) && (
                            <Button size="sm" onClick={() => setIssueOpen(true)}>
                                <Plus className="size-3.5" />
                                Generate install command
                            </Button>
)}
                    </>
                }
            />
            {rows && <InlineError error={error} onRetry={refresh} />}
            <Card flush>
                {rows === null ? (
                    <StateView state="loading" what="install commands" error={error} onRetry={refresh} />
                ) : rows.length === 0 ? (
                    <StateView state="empty"
                        title="No install commands yet"
                        description="Generate one for a host in this project."
                    />
                ) : (
                    <>
                        <InstallArtifactsTable
                            rows={rows}
                            onRevoke={(r) => setPendingRevoke(r)}
                        />
                        {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} />}
                    </>
                )}
            </Card>

            <IssueInstallDialog
                open={issueOpen}
                onOpenChange={(o) => {
                    setIssueOpen(o);
                    if (!o) refresh();
                }}
                onIssued={(r) => {
                    setLastIssued(r);
                    setIssueOpen(false);
                    refresh();
                }}
                projectID={projectID}
            />
            <IssuedInstallDialog
                result={lastIssued}
                projectSlug={projectSlug}
                onClose={() => setLastIssued(null)}
            />

            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title="Revoke install link?"
                description="The curl command will stop working immediately."
                confirmLabel="Revoke"
                destructive
                onConfirm={confirmRevoke}
            />
        </>
    );
}

function InstallArtifactsTable({
    rows,
    onRevoke,
}: {
    rows: InstallArtifactListItem[];
    onRevoke: (r: InstallArtifactListItem) => void;
}) {
    return (
        <Table>
            <TableHeader>
                <TableRow>
                    <TableHead className="w-[260px]">Download ID</TableHead>
                    <TableHead className="w-[120px]">Target</TableHead>
                    <TableHead>Server</TableHead>
                    <TableHead className="w-[110px]">Status</TableHead>
                    <TableHead className="w-[90px]">Uses</TableHead>
                    <TableHead className="w-[120px]">Expires</TableHead>
                    <TableHead>Last used</TableHead>
                    <TableHead className="w-[80px]" />
                </TableRow>
            </TableHeader>
            <TableBody>
                {rows.map((r) => (
                    <TableRow key={r.download_id}>
                        <TableCell>
                            <Mono>{r.download_id}</Mono>
                        </TableCell>
                        <TableCell>
                            {r.target_os || r.target_arch ? (
                                `${r.target_os || "any"}/${r.target_arch || "any"}`
                            ) : (
                                <span className="text-text-muted">—</span>
                            )}
                        </TableCell>
                        <TableCell>
                            <Mono>{r.server_endpoint}</Mono>
                        </TableCell>
                        <TableCell>
                            <StatusBadge status={r.status} />
                        </TableCell>
                        <TableCell>
                            {r.uses ?? 0}/{r.max_uses ?? 1}
                        </TableCell>
                        <TableCell>{fromNow(r.expires_at)}</TableCell>
                        <TableCell>
                            {r.consumed_at ? (
                                <span>
                                    {fromNow(r.consumed_at)}
                                    {r.consumed_ip ? ` · ${r.consumed_ip}` : ""}
                                </span>
                            ) : (
                                <span className="text-text-muted">—</span>
                            )}
                        </TableCell>
                        <TableCell>
                            {!r.revoked && r.status !== "consumed" && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-danger hover:text-danger"
                                    aria-label={`Revoke ${r.download_id}`}
                                    onClick={() => onRevoke(r)}
                                >
                                    <Trash2 className="size-3.5" />
                                </Button>
                            )}
                        </TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    );
}
