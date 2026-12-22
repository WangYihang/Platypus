import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useCurrentProject } from "@/layout/ProjectShell";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import RelativeTime from "@/components/RelativeTime";
import { usePagedList } from "@/lib/queries/paged";
import Mono from "../../../components/Mono";
import Toolbar from "../../../components/Toolbar";
import {
    EnrollmentTokenListItem,
    IssueEnrollmentTokenResponse,
    listEnrollmentTokens,
    revokeEnrollmentToken,
} from "../../../lib/api";
import { FIXED_TABLE } from "@/lib/useTableState";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import StatusBadge from "../StatusBadge";
import IssuePATDialog from "./IssuePATDialog";
import IssuedPATDialog from "./IssuedPATDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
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

    const queryKey = ["enrollmentTokens", projectID, filter] as const;
    const page = usePagedList(queryKey, (cursor) => listEnrollmentTokens(projectID, filter === "all", cursor));
    const refresh = () => void queryClient.invalidateQueries({ queryKey });
    const columns = useMemo(() => enrollmentColumns(setPendingRevoke), []);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeEnrollmentToken(projectID, pendingRevoke.token_id);
        toast.success("Enrollment token revoked");
        refresh();
    }

    return (
        <>
            <Toolbar
                onRefresh={refresh}
                refreshing={page.isFetching}
                actions={
                    !isForbidden(page.error) && (
                        <Button size="sm" onClick={() => setIssueOpen(true)}>
                            <Plus className="size-3.5" />
                            Issue enrollment token
                        </Button>
                    )
                }
            >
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
            </Toolbar>
            <DataTable<EnrollmentTokenListItem>
                mode="server"
                id="enrollment-tokens"
                noun="enrollment token"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(r) => r.token_id}
                empty={
                    <StateView
                        state="empty"
                        title={filter === "all" ? "No enrollment tokens issued yet" : "No active enrollment tokens"}
                        description="Prefer the install command tab unless you need raw enrollment tokens for a CI pipeline."
                    />
                }
            />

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

const secondary = "text-text-secondary";

const enrollmentColumns = (
    revoke: (r: EnrollmentTokenListItem) => void,
): ServerColumn<EnrollmentTokenListItem>[] => [
    { id: "id", header: "Token ID", primary: true, cell: (r) => <Mono>{r.token_id}</Mono> },
    {
        id: "description",
        header: "Description",
        phone: "below",
        className: `whitespace-normal ${secondary}`,
        cell: (r) => r.description || "—",
    },
    { id: "status", header: "Status", phone: "beside", cell: (r) => <StatusBadge status={r.status} /> },
    {
        id: "uses",
        header: "Uses",
        phone: "left",
        className: secondary,
        cell: (r) => `${r.uses}/${r.max_uses ?? "Unlimited"}`,
    },
    {
        id: "expires",
        header: "Expires",
        phone: "right",
        className: secondary,
        cell: (r) => (r.expires_at ? <RelativeTime value={r.expires_at} /> : "Never"),
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "beside",
        cell: (r) =>
            !r.revoked && r.status === "pending" && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label={`Revoke ${r.token_id}`}
                    onClick={() => revoke(r)}
                >
                    <Trash2 />
                </Button>
            ),
    },
];
