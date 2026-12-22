import { useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import Listeners from "./Listeners";

interface Connection {
    proto: string;
    localAddr: string;
    localPort: number;
    peerAddr?: string;
    peerPort?: number;
    state: string;
    // From sys-net-linux 1.1.0 on.
    pid?: number;
    process?: string;
}

interface ConnectionsResponse extends PluginAnswer {
    connections?: Connection[];
}

const CONNECTIONS: readonly CompleteColumn<Connection>[] = [
    field("localPort", "Local", { primary: true, mono: true, text: (c) => `${c.localAddr}:${c.localPort}` }),
    field("peerPort", "Peer", { mono: true, phone: "left", text: peer }),
    field("state", "State", { filter: true, phone: "beside" }),
    field("proto", "Protocol", { filter: true, phone: "right" }),
    field("process", "Process", { mono: true, text: (c) => c.process && `${c.process} (${c.pid})` }),
];

function peer(c: Connection) {
    return c.peerAddr && c.peerPort ? `${c.peerAddr}:${c.peerPort}` : undefined;
}

type View = "listeners" | "connections";

export function Network(plugin: PluginUIProps) {
    const [view, setView] = useState<View>("listeners");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "listeners", label: "Listeners" },
                    { value: "connections", label: "Connections" },
                ]}
            />
            {view === "listeners" ? (
                <Listeners {...plugin} />
            ) : (
                <PluginTable<ConnectionsResponse, Connection>
                    plugin={plugin}
                    method="list_connections"
                    id="connections"
                    noun="connection"
                    paged
                    rowsFrom={(r) => r.connections}
                    rowID={(c) => `${c.proto} ${c.localAddr}:${c.localPort} ${peer(c)}`}
                    columns={CONNECTIONS}
                    search="Search address, port or process"
                    refreshMs={15_000}
                    empty="No connections"
                />
            )}
        </div>
    );
}
