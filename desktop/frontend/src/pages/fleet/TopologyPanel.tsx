import { useMemo, useState } from "react";

import Card from "../../components/Card";
import { useCurrentProject } from "../../layout/ProjectShell";
import { font, palette, space } from "../../layout/theme";

import MeshGraph from "../../components/topology/MeshGraph";
import MachineDetailPanel from "../../components/topology/MachineDetailPanel";
import LinkDetailPanel from "../../components/topology/LinkDetailPanel";
import { useTopology } from "../hooks/useTopology";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import Toolbar from "@/components/Toolbar";

import HostsViewSwitch from "./HostsViewSwitch";

// TopologyPanel is the hosts as a graph: the agents and the mesh links
// between them. It is the other view of the host list and is loaded, with
// its graph library, when it is opened.
export default function TopologyPanel() {
    const project = useCurrentProject();
    const state = useTopology(project.id);

    const [selectedMachine, setSelectedMachine] = useState<string | null>(null);
    const [selectedLink, setSelectedLink] = useState<string | null>(null);

    const machine = useMemo(
        () => (state.snapshot?.machines ?? []).find((m) => m.host_id === selectedMachine) ?? null,
        [state.snapshot, selectedMachine],
    );
    const link = useMemo(() => {
        if (!state.snapshot || !selectedLink) return null;
        const [a, b] = selectedLink.split("|");
        return (state.snapshot.links ?? []).find(
            (l) => (l.a === a && l.b === b) || (l.a === b && l.b === a),
        ) ?? null;
    }, [state.snapshot, selectedLink]);

    return (
        // The margins are PageBody's: the switch is where the list has it.
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 pt-1 pb-8 md:px-8">
            <Toolbar leading={<HostsViewSwitch value="hosts/topology" />} />
            {!state.snapshot ? (
                <StateView state="loading" what="the mesh" error={state.error} />
            ) : (
                <InlineError error={state.error} />
            )}

            {state.snapshot && (
                <Card flush className="relative min-h-100 grow basis-0">
                    <div className="absolute inset-0">
                        {(state.snapshot.machines ?? []).length === 0 &&
                            (state.snapshot.mesh_nodes ?? []).length === 0 && (
                                <div
                                    style={{
                                        position: "absolute",
                                        inset: 0,
                                        display: "flex",
                                        flexDirection: "column",
                                        alignItems: "center",
                                        justifyContent: "center",
                                        color: palette.textMuted,
                                        fontSize: font.size.sm,
                                        gap: 4,
                                        textAlign: "center",
                                        padding: space[6],
                                    }}
                                >
                                    <span style={{ color: palette.textSecondary }}>
                                        No mesh topology yet
                                    </span>
                                    <span>
                                        Agents and the links between them appear here as the
                                        mesh comes up. List has every enrolled host.
                                    </span>
                                </div>
                            )}
                        <MeshGraph
                            machines={state.snapshot.machines ?? []}
                            meshNodes={state.snapshot.mesh_nodes ?? []}
                            links={state.snapshot.links ?? []}
                            linkRates={state.linkRates}
                            onSelectMachine={setSelectedMachine}
                            onSelectLink={setSelectedLink}
                        />
                    </div>
                </Card>
            )}

            <MachineDetailPanel
                machine={machine}
                series={machine ? state.machineHistory.get(machine.host_id) : undefined}
                liveSessions={machine?.sessions ?? []}
                onClose={() => setSelectedMachine(null)}
            />
            <LinkDetailPanel
                projectId={project.id}
                link={link}
                rate={link ? state.linkRates.get(selectedLink ?? "") : undefined}
                onClose={() => setSelectedLink(null)}
            />
        </div>
    );
}
