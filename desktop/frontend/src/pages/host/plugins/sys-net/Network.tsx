import { useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

interface Listener {
    proto: string;
    localAddr: string;
    localPort: number;
    pid?: number;
    comm?: string;
}

interface Connection {
    proto: string;
    localAddr: string;
    localPort: number;
    peerAddr?: string;
    peerPort?: number;
    state: string;
}

interface ListenersResponse extends PluginAnswer {
    listeners?: Listener[];
}

interface ConnectionsResponse extends PluginAnswer {
    connections?: Connection[];
}

const LISTENERS: readonly CompleteColumn<Listener>[] = [
    field("localPort", "Port", { primary: true, mono: true }),
    field("localAddr", "Local address", { mono: true, phone: "left" }),
    field("proto", "Protocol", { filter: true, phone: "beside" }),
    field("comm", "Process", { mono: true, phone: "right" }),
];

const CONNECTIONS: readonly CompleteColumn<Connection>[] = [
    field("localPort", "Local", { primary: true, mono: true, text: (c) => `${c.localAddr}:${c.localPort}` }),
    field("peerPort", "Peer", { mono: true, phone: "left", text: peer }),
    field("state", "State", { filter: true, phone: "beside" }),
    field("proto", "Protocol", { filter: true, phone: "right" }),
];

function peer(c: Connection) {
    return c.peerAddr && c.peerPort ? `${c.peerAddr}:${c.peerPort}` : undefined;
}

const BY_PORT = { id: "localPort", desc: false };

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
                <PluginTable<ListenersResponse, Listener>
                    plugin={plugin}
                    method="list_listeners"
                    id="listeners"
                    noun="listener"
                    paged
                    rowsFrom={(r) => r.listeners}
                    // Processes can share a port (SO_REUSEPORT).
                    rowID={(l) => `${l.proto} ${l.localAddr} ${l.localPort} ${l.pid}`}
                    columns={LISTENERS}
                    defaultSort={BY_PORT}
                    search="Search port, address or process"
                    refreshMs={15_000}
                    empty="No listening sockets"
                />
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
                    search="Search address or port"
                    refreshMs={15_000}
                    empty="No connections"
                />
            )}
        </div>
    );
}
