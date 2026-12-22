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
    EnrollmentTokenListItem,
    IssueEnrollmentTokenResponse,
    listEnrollmentTokens,
    revokeEnrollmentToken,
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
import IssuePATDialog from "./IssuePATDialog";
import IssuedPATDialog from "./IssuedPATDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import { isForbidden } from "@/lib/deniedPermission";

// PATPanel is the management view for raw enrollment tokens —
// long-lived credentials a CI / scripted flow can submit at /enroll
// without going through the install-command shape. The panel mirrors
// InstallPanel structurally so the two tabs feel like siblings.
export default function PATPanel() {
    const { id: projectID } = useCurrentProject();
    const queryClient = useQueryClient();
    const [filter, setFilter] = useState<"active" | "all">("active");
    const [issueOpen, setIssueOpen] = useState(false);
    const [lastIssued, setLastIssued] =
        useState<IssueEnrollmentTokenResponse | null>(null);
    const [pendingRevoke, setPendingRevoke] =
        useState<EnrollmentTokenListItem | null>(null);

    // Stable identity: this is a useCallback dependency below, and a
    // fresh array literal each render meant that callback was rebuilt
    // every time.
    const enrollmentTokensKey = useMemo(
        () => ["enrollmentTokens", projectID, filter] as const,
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
    } = usePagedList(enrollmentTokensKey, (cursor) => listEnrollmentTokens(projectID, filter === "all", cursor));
    const refresh = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: enrollmentTokensKey });
    }, [queryClient, enrollmentTokensKey]);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeEnrollmentToken(projectID, pendingRevoke.token_id);
        toast.success("Enrollment token revoked");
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
                                Issue enrollment token
                            </Button>
)}
                    </>
                }
            />
            {rows && <InlineError error={error} onRetry={refresh} />}
            <Card flush>
                {rows === null ? (
                    <StateView state="loading" what="enrollment tokens" error={error} onRetry={refresh} />
                ) : rows.length === 0 ? (
                    <StateView state="empty"
                        title="No enrollment tokens issued yet"
                        description="Prefer the install command tab unless you need raw enrollment tokens for a CI pipeline."
                    />
                ) : (
                    <>
                        <PATTable
                            rows={rows}
                            onRevoke={(r) => setPendingRevoke(r)}
                        />
                        {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} />}
                    </>
                )}
            </Card>

            <IssuePATDialog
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
            <IssuedPATDialog result={lastIssued} onClose={() => setLastIssued(null)} />

            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title="Revoke enrollment token?"
                description="The token will be rejected on any subsequent enrollment attempt."
                confirmLabel="Revoke"
                destructive
                onConfirm={confirmRevoke}
            />
        </>
    );
}

function PATTable({
    rows,
    onRevoke,
}: {
    rows: EnrollmentTokenListItem[];
    onRevoke: (r: EnrollmentTokenListItem) => void;
}) {
    return (
        <Table>
            <TableHeader>
                <TableRow>
                    <TableHead className="w-[260px]">Token ID</TableHead>
                    <TableHead>Description</TableHead>
                    <TableHead className="w-[110px]">Status</TableHead>
                    <TableHead className="w-[80px]">Uses</TableHead>
                    <TableHead className="w-[120px]">Expires</TableHead>
                    <TableHead className="w-[80px]" />
                </TableRow>
            </TableHeader>
            <TableBody>
                {rows.map((r) => (
                    <TableRow key={r.token_id}>
                        <TableCell>
                            <Mono>{r.token_id}</Mono>
                        </TableCell>
                        <TableCell>
                            {r.description || (
                                <span className="text-text-muted">—</span>
                            )}
                        </TableCell>
                        <TableCell>
                            <StatusBadge status={r.status} />
                        </TableCell>
                        <TableCell>
                            {r.uses}/{r.max_uses ?? "Unlimited"}
                        </TableCell>
                        <TableCell>
                            {r.expires_at ? fromNow(r.expires_at) : "Never"}
                        </TableCell>
                        <TableCell>
                            {!r.revoked && r.status === "pending" && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-danger hover:text-danger"
                                    aria-label={`Revoke ${r.token_id}`}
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
