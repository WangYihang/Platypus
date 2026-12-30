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
import { counted } from "@/lib/nouns";
import { whyNot } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";
import { severityLabel, severityTone } from "@/lib/severity";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";
import AcceptDialog from "@/pages/host/plugins/sys-files-read/AcceptDialog";
import { stateItems } from "@/pages/host/plugins/sys-files-read/fileStates";
import { locale, type T, useT } from "@/i18n";

import NotUpdated from "./NotUpdated";

const KINDS = ["file_integrity"] as const;
const NO_FILTERS: readonly never[] = [];

// FileChangesPage is the changes of watched files that nobody has reviewed,
// over all hosts: the same change on many hosts is one row (#466).
export default function FileChangesPage() {
    const t = useT();
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const state = useTableState(NO_FILTERS);
    const why = whyNot(useAccess(project.id), "inventory:accept");
    const [accepting, setAccepting] = useState<FileGroup | null>(null);
    const q = state.q.trim();
    const query = useQuery({ queryKey: [...qk.fileGroups(project.id), q], queryFn: () => listFileGroups(project.id, q) });
    const columns = useMemo(() => groupColumns(t, project.slug, why, setAccepting), [t, project.slug, why]);
    const { groups, total = 0 } = query.data ?? {};
    return (
        <PageBody>
            <NotUpdated kinds={KINDS} />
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
                search={t("inventory:changes.search")}
                notice={
                    groups &&
                    total > groups.length && (
                        <Alert>
                            {t("inventory:changes.some", { n: groups.length, total })}
                        </Alert>
                    )
                }
                detail={(g) => <GroupDetails group={g} slug={project.slug} />}
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={t("inventory:changes.none")}
                        description={t("inventory:changes.noneWhy")}
                    />
                }
            />
            {accepting && (
                <AcceptDialog
                    what={t("inventory:changes.on", { path: accepting.path, hosts: counted(t, "host", accepting.hosts_total, accepting.hosts_total) })}
                    accept={(note) => acceptFileGroup(project.id, accepting, note)}
                    onClose={() => setAccepting(null)}
                    onAccepted={() => void queryClient.invalidateQueries({ queryKey: qk.fileGroups(project.id) })}
                />
            )}
        </PageBody>
    );
}

const groupColumns = (t: T, slug: string, why: string, accept: (g: FileGroup) => void): CompleteColumn<FileGroup>[] => [
    {
        id: "severity",
        header: t("inventory:column.severity"),
        phone: "beside",
        cell: (g) => <Badge tone={severityTone(g.severity)}>{severityLabel(g.severity)}</Badge>,
    },
    {
        id: "path",
        header: t("inventory:column.file"),
        primary: true,
        search: (g) => g.path,
        cell: (g) => (
            <>
                <span className="font-mono text-xs wrap-anywhere">{g.path}</span>
                {g.state.type === "missing" && <div className="text-xs text-text-muted">{t("inventory:changes.removed")}</div>}
            </>
        ),
    },
    {
        id: "hosts",
        header: t("inventory:column.hosts"),
        phone: "left",
        sort: (g) => g.hosts_total,
        cell: ({ hosts: [first], hosts_total }) =>
            first && hosts_total === 1 ? (
                <HostLink project={slug} id={first.host_id} name={first.hostname} view="file-integrity" />
            ) : (
                counted(t, "host", hosts_total, hosts_total)
            ),
    },
    {
        id: "seen",
        header: t("inventory:changes.lastFound"),
        phone: "right",
        className: "text-text-secondary",
        sort: (g) => g.last_seen_unix,
        cell: (g) => <Ago at={new Date(g.last_seen_unix * 1000)} />,
    },
    {
        id: "actions",
        header: t("inventory:column.actions"),
        actions: true,
        cell: (g) => (
            <GatedButton why={why} size="sm" variant="outline" onClick={() => accept(g)}>
                {t("inventory:changes.accept")}
            </GatedButton>
        ),
    },
];

function GroupDetails({ group: g, slug }: { group: FileGroup; slug: string }) {
    const t = useT();
    const more = g.hosts_total - g.hosts.length;
    return (
        <DataList
            items={[
                {
                    label: t("inventory:column.hosts"),
                    value: (
                        <span className="flex flex-wrap gap-x-3 gap-y-1">
                            {g.hosts.map((h) => (
                                <HostLink key={h.host_id} project={slug} id={h.host_id} name={h.hostname} view="file-integrity" />
                            ))}
                            {more > 0 && <span className="text-text-secondary">{t("inventory:moreHosts", { n: more })}</span>}
                        </span>
                    ),
                },
                ...stateItems(g),
                { label: t("inventory:changes.firstFound"), value: new Date(g.first_seen_unix * 1000).toLocaleString(locale()) },
            ]}
        />
    );
}
