import { useMemo, useState } from "react";
import { ChevronDown } from "lucide-react";

import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import LinkDetailPanel from "@/components/topology/LinkDetailPanel";
import MachineDetailPanel from "@/components/topology/MachineDetailPanel";
import MeshGraph from "@/components/topology/MeshGraph";
import { useScrollPast } from "@/components/topology/useScrollPast";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { TopologyMachine, TopologySnapshot } from "@/lib/api";
import { type TopologyState, useTopology } from "@/pages/hooks/useTopology";

import { plural } from "./agentUpgrades";

const NO_MACHINES: TopologyMachine[] = [];
const nameOf = (m: TopologyMachine) => m.hostname || m.host_id.slice(0, 12);

interface Props {
    projectID: string;
    /** The graph is part of a page that scrolls: the wheel zooms it only with
     *  ctrl or cmd, and one finger scrolls past it. */
    pageScrolls?: boolean;
}

// HostTopology is the hosts as a graph, with the mesh links between them, as
// large as what it is in. A host or a link opens its details.
export default function HostTopology({ projectID, pageScrolls = false }: Props) {
    const topology = useTopology(projectID);
    const { snapshot, error, refetch } = topology;
    if (!snapshot) return <StateView state="loading" what="the mesh" error={error} onRetry={refetch} />;
    if (!snapshot.machines?.length && !snapshot.mesh_nodes?.length) {
        return (
            <StateView
                state="empty"
                title="No mesh topology yet"
                description="Agents and the links between them appear here as the mesh comes up. The host list has every enrolled host."
            />
        );
    }
    return (
        <div className="flex size-full flex-col">
            <InlineError error={error} className="m-3" />
            <Graph projectID={projectID} pageScrolls={pageScrolls} snapshot={snapshot} topology={topology} />
        </div>
    );
}

function Graph({
    projectID,
    pageScrolls,
    snapshot,
    topology: { linkRates, machineHistory },
}: Required<Props> & { snapshot: TopologySnapshot; topology: TopologyState }) {
    const [selectedMachine, setSelectedMachine] = useState<string | null>(null);
    const [selectedLink, setSelectedLink] = useState<string | null>(null);
    const scrollPast = useScrollPast();
    const machines = snapshot.machines ?? NO_MACHINES;
    const links = snapshot.links ?? [];
    const machine = machines.find((m) => m.host_id === selectedMachine) ?? null;
    const link = links.find((l) => selectedLink === `${l.a}|${l.b}` || selectedLink === `${l.b}|${l.a}`) ?? null;
    return (
        <>
            <div className="relative min-h-0 flex-1" {...(pageScrolls && scrollPast)}>
                <MeshGraph
                    label={`Topology of ${plural(machines.length, "host")} with ${plural(links.length, "mesh link")}`}
                    machines={machines}
                    meshNodes={snapshot.mesh_nodes ?? []}
                    links={links}
                    linkRates={linkRates}
                    onSelectMachine={setSelectedMachine}
                    onSelectLink={setSelectedLink}
                />
                {machines.length > 0 && <OpenHost machines={machines} onOpen={setSelectedMachine} />}
            </div>
            <MachineDetailPanel
                machine={machine}
                series={machine ? machineHistory.get(machine.host_id) : undefined}
                liveSessions={machine?.sessions ?? []}
                onClose={() => setSelectedMachine(null)}
            />
            <LinkDetailPanel
                projectId={projectID}
                link={link}
                rate={link ? linkRates.get(selectedLink ?? "") : undefined}
                onClose={() => setSelectedLink(null)}
            />
        </>
    );
}

// OpenHost lists the hosts of the graph, which is a picture: this is the way
// to one of them without a mouse, or without searching for it.
function OpenHost({ machines, onOpen }: { machines: TopologyMachine[]; onOpen: (hostID: string) => void }) {
    const sorted = useMemo(
        () => machines.toSorted((a, b) => nameOf(a).localeCompare(nameOf(b), undefined, { numeric: true })),
        [machines],
    );
    return (
        <div className="absolute top-3 left-3 bg-main">
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button size="sm" variant="outline">
                        Open a host
                        <ChevronDown />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="max-w-72">
                    {sorted.map((m) => (
                        <DropdownMenuItem key={m.host_id} onSelect={() => onOpen(m.host_id)}>
                            <span className="truncate">{nameOf(m)}</span>
                        </DropdownMenuItem>
                    ))}
                </DropdownMenuContent>
            </DropdownMenu>
        </div>
    );
}
