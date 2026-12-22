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
    InstallArtifactListItem,
    IssueInstallResponse,
    listInstallArtifacts,
    revokeInstallArtifact,
} from "../../../lib/api";
import { FIXED_TABLE } from "@/lib/useTableState";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import StatusBadge from "../StatusBadge";
import IssueInstallDialog from "./IssueInstallDialog";
import IssuedInstallDialog from "./IssuedInstallDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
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

    const queryKey = ["installArtifacts", projectID, filter] as const;
    const page = usePagedList(queryKey, (cursor) => listInstallArtifacts(projectID, filter === "all", { cursor }));
    const refresh = () => void queryClient.invalidateQueries({ queryKey });
    const columns = useMemo(() => installColumns(setPendingRevoke), []);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeInstallArtifact(projectID, pendingRevoke.download_id);
        toast.success("Install link revoked");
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
                            Generate install command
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
            <DataTable<InstallArtifactListItem>
                mode="server"
                id="install-commands"
                noun="install command"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(r) => r.download_id}
                empty={
                    <StateView
                        state="empty"
                        title={filter === "all" ? "No install commands yet" : "No active install commands"}
                        description="Generate one for a host in this project."
                    />
                }
            />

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

const secondary = "text-text-secondary";

const installColumns = (
    revoke: (r: InstallArtifactListItem) => void,
): ServerColumn<InstallArtifactListItem>[] => [
    { id: "id", header: "Download ID", primary: true, cell: (r) => <Mono>{r.download_id}</Mono> },
    {
        id: "target",
        header: "Target",
        phone: "left",
        className: secondary,
        cell: (r) => (r.target_os || r.target_arch ? `${r.target_os || "any"}/${r.target_arch || "any"}` : "—"),
    },
    { id: "server", header: "Server", className: secondary, cell: (r) => <Mono>{r.server_endpoint}</Mono> },
    { id: "status", header: "Status", phone: "beside", cell: (r) => <StatusBadge status={r.status} /> },
    { id: "uses", header: "Uses", className: secondary, cell: (r) => `${r.uses ?? 0}/${r.max_uses ?? 1}` },
    {
        id: "expires",
        header: "Expires",
        phone: "right",
        className: secondary,
        cell: (r) => <RelativeTime value={r.expires_at} />,
    },
    {
        id: "used",
        header: "Last used",
        className: secondary,
        cell: (r) =>
            r.consumed_at ? (
                <>
                    <RelativeTime value={r.consumed_at} />
                    {r.consumed_ip ? ` · ${r.consumed_ip}` : ""}
                </>
            ) : (
                "—"
            ),
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "beside",
        cell: (r) =>
            !r.revoked && r.status !== "consumed" && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label={`Revoke ${r.download_id}`}
                    onClick={() => revoke(r)}
                >
                    <Trash2 />
                </Button>
            ),
    },
];
