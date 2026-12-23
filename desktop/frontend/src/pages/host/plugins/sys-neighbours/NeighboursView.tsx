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
import { useT } from "@/i18n";

const COLUMNS: ServerColumn<HostNeighbour>[] = [
    { id: "machine", header: "Machine", primary: true, cell: (n) => <Machine {...n} /> },
    { id: "state", header: "Known as", phone: "below", cell: (n) => <Known machine={n} /> },
    {
        id: "interface",
        header: "Interface",
        phone: "left",
        className: "text-text-secondary",
        cell: (n) => <span className="font-mono text-xs">{n.interface}</span>,
    },
    {
        id: "last_seen",
        header: "Last answered",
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
            hint="They are read when the agent connects, on a schedule, and with “Collect now”. Nothing is sent into the network."
            queryKey={queryKey}
            api={hostNeighbours}
            findings={null}
            off={off && <SwitchedOff />}
        >
            {(audit) => (
                <>
                    <Section title="Neighbours" aside={<AllMachines />}>
                        <AuditTable<HostNeighbour>
                            {...host}
                            id="neighbours"
                            noun="machine"
                            audit={audit}
                            queryKey={queryKey}
                            list={hostNeighbours.list}
                            filter={{}}
                            state={state}
                            columns={COLUMNS}
                            rowID={(n) => `${n.mac} ${n.interface}`}
                            search="Search address or MAC"
                            detail={(n) => <MachineDetails machine={n} />}
                            empty={
                                <StateView
                                    state="empty"
                                    title="No neighbours"
                                    description="The host talked to no machine on its own networks shortly before."
                                />
                            }
                        />
                    </Section>
                    <Section title="Coverage">
                        <p className="text-text-secondary">
                        Read from the kernel, which keeps who answered this host in the last minutes. Quiet machines are missing, and so are
                        networks that exist only inside the host, such as those of containers.
                        </p>
                    </Section>
                </>
            )}
        </AuditView>
    );
}

const AllMachines = () => (
    <Link to={projectHref(useCurrentProject().slug, "inventory/machines")} className="hover:text-text-primary hover:underline">
        Machines of all hosts
    </Link>
);

function SwitchedOff() {
    return (
        <Alert title="Neighbours are not collected from this host">
            The inventory policy leaves them out, as it does by default, because they list machines of other people too. It is in the{" "}
            <Link
                to={projectHref(useCurrentProject().slug, "settings/collection")}
                className="text-text-primary underline underline-offset-2"
            >
                data collection settings
            </Link>{" "}
            of the project.
        </Alert>
    );
}
