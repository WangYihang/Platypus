import { useMemo } from "react";
import { ArchiveRestore } from "lucide-react";
import { toast } from "sonner";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type Host, listArchivedHosts, restoreHost } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";
import { useT } from "@/i18n";

const secondary = "text-text-secondary";

// ArchivedHostsPage is the other half of archiving being reversible: the
// row of an archived host keeps its recordings, scans and audits, and can be
// put back here. A host whose agent enrolls again comes back by itself, so
// what stays here is a machine that is gone or offline.
export default function ArchivedHostsPage() {
    const t = useT();
    const project = useCurrentProject();
    const page = usePagedList(qk.archivedHosts(project.id), (cursor) => listArchivedHosts(project.id, cursor));
    const columns = useMemo(
        (): ServerColumn<Host>[] => [
            { id: "host", header: t("hosts:columns.host"), primary: true, cell: (h) => <HostLink project={project.slug} id={h.id} name={h.hostname} /> },
            { id: "os", header: t("hosts:columns.os"), phone: "left", className: secondary, cell: (h) => h.os || "—" },
            {
                id: "archived",
                header: t("hosts:archived.when"),
                phone: "right",
                className: secondary,
                cell: (h) => (h.archived_at ? <RelativeTime value={h.archived_at} /> : "—"),
            },
            {
                id: "reason",
                header: t("hosts:archived.reason"),
                phone: "below",
                className: `whitespace-normal ${secondary}`,
                cell: (h) => h.archived_reason || "—",
            },
            {
                id: "restore",
                header: t("common:actions.restore"),
                actions: true,
                phone: "beside",
                cell: (h) => <Restore host={h} projectID={project.id} />,
            },
        ],
        [t, project.id, project.slug],
    );
    return (
        <PageBody>
            <DataTable<Host>
                mode="server"
                id="archived-hosts"
                noun="archived host"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(h) => h.id}
                empty={
                    <StateView
                        state="empty"
                        title={t("hosts:archived.none")}
                        description={t("hosts:archived.noneHint")}
                    />
                }
            />
        </PageBody>
    );
}

function Restore({ host, projectID }: { host: Host; projectID: string }) {
    const t = useT();
    const qc = useQueryClient();
    const restore = useMutation({
        mutationFn: () => restoreHost(projectID, host.id),
        onSuccess: () => {
            toast.success(t("hosts:archived.restored"));
            void qc.invalidateQueries({ queryKey: qk.archivedHosts(projectID) });
            void qc.invalidateQueries({ queryKey: qk.hosts(projectID) });
        },
        onError: (e) => toast.error(humanizeError(e)),
    });
    return (
        <Button
            size="sm"
            variant="outline"
            loading={restore.isPending}
            onClick={() => restore.mutate()}
            aria-label={t("hosts:archived.restore", { host: host.hostname || host.id })}
        >
            <ArchiveRestore />
            {t("common:actions.restore")}
        </Button>
    );
}
