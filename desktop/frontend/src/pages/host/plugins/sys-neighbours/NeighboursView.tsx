import { useMemo } from "react";
import { Radar } from "lucide-react";
import { Link } from "react-router-dom";

import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type HostNeighbour, hostNeighbours } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";
import { Known, Machine, MachineDetails } from "@/pages/inventory/machines";

import type { PluginUIProps } from "../registry";
import AuditTable from "../shared/AuditTable";
import AuditView from "../shared/AuditView";
import { useInventoryStatus } from "../shared/CollectionStatus";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const columns = (t: T): ServerColumn<HostNeighbour>[] => [
    { id: "machine", header: t("system:neighbours.machine"), primary: true, cell: (n) => <Machine {...n} /> },
    { id: "state", header: t("system:neighbours.knownAs"), phone: "below", cell: (n) => <Known machine={n} /> },
    {
        id: "interface",
        header: t("system:neighbours.interface"),
        phone: "left",
        className: "text-text-secondary",
        cell: (n) => <span className="font-mono text-xs">{n.interface}</span>,
    },
    {
        id: "last_seen",
        header: t("system:neighbours.lastAnswered"),
        phone: "right",
        className: "text-text-secondary",
        cell: (n) => <Ago at={new Date(n.last_seen_unix * 1000)} />,
    },
];

// NeighboursView is whom the host's kernel knew on its networks at the last
// collection (#490).
export default function NeighboursView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const host = { projectID, hostID, active };
    const state = useTableState([]);
    const shown = useMemo(() => columns(t), [t]);
    const queryKey = qk.hostNeighbours(projectID, hostID);
    const { data: status } = useInventoryStatus(projectID, hostID, active);
    const off = status?.kinds.find((k) => k.kind === "neighbours")?.auto_collect === false;
    return (
        <AuditView
            {...host}
            kind="neighbours"
            what={t("system:neighbours.these")}
            none={t("system:neighbours.notCollected")}
            noun="machine"
            icon={<Radar />}
            hint={t("system:neighbours.hint")}
            queryKey={queryKey}
            api={hostNeighbours}
            findings={null}
            off={off && <SwitchedOff />}
        >
            {(audit) => (
                <>
                    <Section title={t("system:neighbours.title")} aside={<AllMachines />}>
                        <AuditTable<HostNeighbour>
                            {...host}
                            id="neighbours"
                            noun="machine"
                            audit={audit}
                            queryKey={queryKey}
                            list={hostNeighbours.list}
                            filter={{}}
                            state={state}
                            columns={shown}
                            rowID={(n) => `${n.mac} ${n.interface}`}
                            search={t("system:neighbours.search")}
                            detail={(n) => <MachineDetails machine={n} />}
                            empty={
                                <StateView
                                    state="empty"
                                    title={t("system:neighbours.none")}
                                    description={t("system:neighbours.noneWhy")}
                                />
                            }
                        />
                    </Section>
                    <Section title={t("system:shared.coverage")}>
                        <p className="text-text-secondary">{t("system:neighbours.coverage")}</p>
                    </Section>
                </>
            )}
        </AuditView>
    );
}

function AllMachines() {
    const t = useT();
    return (
        <Link to={projectHref(useCurrentProject().slug, "inventory/machines")} className="hover:text-text-primary hover:underline">
            {t("system:neighbours.allMachines")}
        </Link>
    );
}

function SwitchedOff() {
    const t = useT();
    const settings = projectHref(useCurrentProject().slug, "settings/collection");
    return (
        <Alert title={t("system:neighbours.off.title")}>
            <Trans
                k="system:neighbours.off.why"
                parts={{ settings: <Link to={settings} className="text-text-primary underline underline-offset-2" /> }}
            />
        </Alert>
    );
}
