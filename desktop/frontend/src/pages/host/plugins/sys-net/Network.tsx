// Network tab — sys-net-{linux,darwin,windows} share the same wire
// shape. The component renders a top-level toggle: Listeners |
// Connections, swapping the underlying RPC method.

import { useState } from "react";

import RPCTable, { type Column } from "../shared/RPCTable";
import { space } from "../../../../layout/theme";
import type { PluginUIProps } from "../registry";
import ViewTabs from "@/components/ViewTabs";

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
    pid?: number;
}

interface ListenersResponse {
    listeners?: Listener[];
    error?: string;
    totalCount?: number;
    hasMore?: boolean;
}

interface ConnectionsResponse {
    connections?: Connection[];
    error?: string;
    totalCount?: number;
    hasMore?: boolean;
}

const LISTENER_COLUMNS: ReadonlyArray<Column<Listener>> = [
    {
        field: "localPort",
        label: "Port",
        mono: true,
        primary: true,
        render: (row) => row.localPort,
    },
    { field: "localAddr", label: "Local Addr", mono: true },
    { field: "proto", label: "Proto" },
    {
        field: "comm",
        label: "Process",
        mono: true,
        render: (row) => row.comm ?? "—",
    },
];

const CONNECTION_COLUMNS: ReadonlyArray<Column<Connection>> = [
    {
        field: "localPort",
        label: "Local",
        mono: true,
        primary: true,
        render: (row) => <>{row.localAddr}:{row.localPort}</>,
    },
    {
        field: "peerPort",
        label: "Peer",
        mono: true,
        render: (row) =>
            row.peerAddr && row.peerPort
                ? `${row.peerAddr}:${row.peerPort}`
                : "—",
    },
    { field: "state", label: "State" },
    { field: "proto", label: "Proto" },
];

const STATE_OPTIONS = [
    { value: "", label: "Any" },
    { value: "ESTABLISHED", label: "Established" },
    { value: "TIME_WAIT", label: "Time-wait" },
    { value: "CLOSE_WAIT", label: "Close-wait" },
    { value: "LISTEN", label: "Listen" },
];

type View = "listeners" | "connections";

export function Network({
    pluginID,
    projectID,
    agentID,
    active,
}: PluginUIProps & { pluginID: string }) {
    const [view, setView] = useState<View>("listeners");

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "listeners", label: "Listeners" },
                    { value: "connections", label: "Connections" },
                ]}
            />

            {view === "listeners" ? (
                <RPCTable<ListenersResponse, Listener>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_listeners"
                    active={active}
                    rowsFrom={(r) => r.listeners ?? []}
                    rowKey={(l) =>
                        `${l.proto}:${l.localAddr}:${l.localPort}`
                    }
                    columns={LISTENER_COLUMNS}
                    refreshMs={15000}
                    emptyText="No listening sockets."
                    pagination={{ kind: "offset" }}
                />
            ) : (
                <RPCTable<ConnectionsResponse, Connection>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_connections"
                    active={active}
                    requestForm={[
                        {
                            field: "state",
                            kind: "select",
                            label: "State",
                            options: STATE_OPTIONS,
                            default: "",
                        },
                    ]}
                    buildRequest={(form) =>
                        form.state ? { state: form.state } : {}
                    }
                    rowsFrom={(r) => r.connections ?? []}
                    rowKey={(c) =>
                        `${c.proto}:${c.localAddr}:${c.localPort}:${c.peerAddr ?? ""}:${c.peerPort ?? ""}`
                    }
                    columns={CONNECTION_COLUMNS}
                    refreshMs={15000}
                    emptyText="No connections match."
                    pagination={{ kind: "offset" }}
                />
            )}
        </div>
    );
}
