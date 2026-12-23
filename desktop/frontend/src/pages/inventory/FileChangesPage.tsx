import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";

import Ago from "@/components/Ago";
import DataList from "@/components/DataList";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import GatedButton from "@/components/GatedButton";
import HostLink from "@/components/HostLink";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type FileGroup, acceptFileGroup, listFileGroups } from "@/lib/api";
import { whyNot } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";
import { plural } from "@/pages/fleet/agentUpgrades";
import AcceptDialog from "@/pages/host/plugins/sys-files-read/AcceptDialog";
import { stateItems } from "@/pages/host/plugins/sys-files-read/fileStates";

const NO_FILTERS: readonly never[] = [];

// FileChangesPage is the changes of watched files that nobody has reviewed,
// over all hosts: the same change on many hosts is one row (#466).
export default function FileChangesPage() {
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const state = useTableState(NO_FILTERS);
    const why = whyNot(useAccess(project.id), "inventory:accept");
    const [accepting, setAccepting] = useState<FileGroup | null>(null);
    const q = state.q.trim();
    const query = useQuery({ queryKey: [...qk.fileGroups(project.id), q], queryFn: () => listFileGroups(project.id, q) });
    const columns = useMemo(() => groupColumns(project.slug, why, setAccepting), [project.slug, why]);
    const { groups, total = 0 } = query.data ?? {};
    return (
        <PageBody>
            <DataTable<FileGroup>
                mode="complete"
                id="file-groups"
                noun="change"
                state={state}
                columns={columns}
                rows={groups}
                error={query.error}
                refetch={query.refetch}
                rowID={(g) => `${g.path} ${g.state_hash}`}
                search="Search path"
                notice={
                    groups &&
                    total > groups.length && (
                        <Alert>
                            The {groups.length} on the most hosts are shown, of {total}. Search for a path to find the others.
                        </Alert>
                    )
                }
                detail={(g) => <GroupDetails group={g} slug={project.slug} />}
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title="No change to review"
                        description="Changes of important files, such as accounts, sudo and SSH, are listed here until somebody accepts them. What a package delivers needs no review."
                    />
                }
            />
            {accepting && (
                <AcceptDialog
                    what={`${accepting.path} on ${plural(accepting.hosts_total, "host")}`}
                    accept={(note) => acceptFileGroup(project.id, accepting, note)}
                    onClose={() => setAccepting(null)}
                    onAccepted={() => void queryClient.invalidateQueries({ queryKey: qk.fileGroups(project.id) })}
                />
            )}
        </PageBody>
    );
}

const groupColumns = (slug: string, why: string, accept: (g: FileGroup) => void): CompleteColumn<FileGroup>[] => [
    {
        id: "severity",
        header: "Severity",
        phone: "beside",
        cell: (g) => <Badge tone={severityTone(g.severity)}>{g.severity}</Badge>,
    },
    {
        id: "path",
        header: "File",
        primary: true,
        search: (g) => g.path,
        cell: (g) => (
            <>
                <span className="font-mono text-xs wrap-anywhere">{g.path}</span>
                {g.state.type === "missing" && <div className="text-xs text-text-muted">Removed</div>}
            </>
        ),
    },
    {
        id: "hosts",
        header: "Hosts",
        phone: "left",
        sort: (g) => g.hosts_total,
        cell: ({ hosts: [first], hosts_total }) =>
            first && hosts_total === 1 ? (
                <HostLink project={slug} id={first.host_id} name={first.hostname} view="file-integrity" />
            ) : (
                plural(hosts_total, "host")
            ),
    },
    {
        id: "seen",
        header: "Last found",
        phone: "right",
        className: "text-text-secondary",
        sort: (g) => g.last_seen_unix,
        cell: (g) => <Ago at={new Date(g.last_seen_unix * 1000)} />,
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        cell: (g) => (
            <GatedButton why={why} size="sm" variant="outline" onClick={() => accept(g)}>
                Accept
            </GatedButton>
        ),
    },
];

function GroupDetails({ group: g, slug }: { group: FileGroup; slug: string }) {
    const more = g.hosts_total - g.hosts.length;
    return (
        <DataList
            items={[
                {
                    label: "Hosts",
                    value: (
                        <span className="flex flex-wrap gap-x-3 gap-y-1">
                            {g.hosts.map((h) => (
                                <HostLink key={h.host_id} project={slug} id={h.host_id} name={h.hostname} view="file-integrity" />
                            ))}
                            {more > 0 && <span className="text-text-secondary">and {more} more</span>}
                        </span>
                    ),
                },
                ...stateItems(g),
                { label: "First found", value: new Date(g.first_seen_unix * 1000).toLocaleString() },
            ]}
        />
    );
}
