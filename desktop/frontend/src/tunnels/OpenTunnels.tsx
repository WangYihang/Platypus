import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { field } from "@/components/tableField";
import { Button } from "@/components/ui/button";
import { type T, useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type Tunnel, endTunnel, listTunnels } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";

const POLL_MS = 10_000;

/** useTunnels are the project's open tunnels that the caller may see. */
export const useTunnels = (projectID: string, pollMS: number | false = POLL_MS) =>
    useQuery({ queryKey: qk.tunnels(projectID), queryFn: () => listTunnels(projectID), refetchInterval: pollMS });

// OpenTunnels lists the open tunnels of the project, or through one host,
// each with a button that ends it.
export default function OpenTunnels({ hostID, poll = true }: { hostID?: string; poll?: boolean }) {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const queryClient = useQueryClient();
    const { data, error, refetch } = useTunnels(project.id, poll && POLL_MS);
    const [ending, setEnding] = useState<Tunnel | null>(null);
    const columns = useMemo(() => tunnelColumns(t, project.slug, !hostID, setEnding), [t, project.slug, hostID]);
    const names = { user: ending?.username ?? "", host: ending?.hostname ?? "" };

    async function end() {
        await endTunnel(project.id, ending!.id);
        toast.success(t("tunnels:list.ended"));
        await queryClient.invalidateQueries({ queryKey: qk.tunnels(project.id) });
    }

    return (
        <Section title={t("tunnels:list.title")} aside={access.known && !access.can("projects:settings") && t("tunnels:list.own")}>
            <DataTable<Tunnel>
                mode="complete"
                id="tunnels"
                // i18n-ignore: DataTable builds English sentences around it
                noun="tunnel"
                state={FIXED_TABLE}
                columns={columns}
                rows={data?.filter((row) => !hostID || row.host_id === hostID)}
                error={error}
                refetch={refetch}
                rowID={(row) => row.id}
                empty={<StateView state="empty" title={t("tunnels:list.none")} />}
            />
            <ConfirmDialog
                open={!!ending}
                onOpenChange={(open) => !open && setEnding(null)}
                title={t("tunnels:list.endTitle")}
                description={t("tunnels:list.endText", names)}
                confirmLabel={t("tunnels:list.end")}
                destructive
                onConfirm={end}
            />
        </Section>
    );
}

function tunnelColumns(t: T, project: string, withHost: boolean, end: (tunnel: Tunnel) => void) {
    const host: CompleteColumn<Tunnel> = field("hostname", t("tunnels:list.host"), {
        phone: "left",
        cell: (row) => <HostLink project={project} id={row.host_id} name={row.hostname} view="port-forwarding" />,
    });
    const columns: CompleteColumn<Tunnel>[] = [
        field("username", t("tunnels:list.user"), { primary: true }),
        ...(withHost ? [host] : []),
        field("mode", t("tunnels:list.mode"), { phone: "right", text: (row) => t(`tunnels:list.${row.mode}`) }),
        field("started_at", t("tunnels:list.started"), { phone: withHost ? "below" : "left", cell: (row) => <RelativeTime value={row.started_at} /> }),
        {
            id: "actions",
            header: t("tunnels:list.end"),
            actions: true,
            phone: "beside",
            cell: (row) => (
                <Button
                    variant="ghost"
                    size="sm"
                    className="text-danger hover:text-danger"
                    aria-label={t("tunnels:list.endNamed", { user: row.username, host: row.hostname })}
                    onClick={() => end(row)}
                >
                    {t("tunnels:list.end")}
                </Button>
            ),
        },
    ];
    return columns;
}
