import { useMemo, useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import Listeners from "./Listeners";
import { type T, useT } from "@/i18n";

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

const connectionColumns = (t: T): readonly CompleteColumn<Connection>[] => [
    field("localPort", t("system:network.local"), { primary: true, mono: true, text: (c) => `${c.localAddr}:${c.localPort}` }),
    field("peerPort", t("system:network.peer"), { mono: true, phone: "left", text: peer }),
    field("state", t("system:columns.state"), { filter: true, phone: "beside" }),
    field("proto", t("system:columns.protocol"), { filter: true, phone: "right" }),
    field("process", t("system:columns.process"), { mono: true, text: (c) => c.process && `${c.process} (${c.pid})` }),
];

function peer(c: Connection) {
    return c.peerAddr && c.peerPort ? `${c.peerAddr}:${c.peerPort}` : undefined;
}

type View = "listeners" | "connections";

export function Network(plugin: PluginUIProps) {
    const t = useT();
    const connections = useMemo(() => connectionColumns(t), [t]);
    const [view, setView] = useState<View>("listeners");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "listeners", label: t("system:network.listeners") },
                    { value: "connections", label: t("system:network.connections") },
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
                    columns={connections}
                    search={t("system:network.searchConnections")}
                    refreshMs={15_000}
                    empty={t("system:network.noConnections")}
                />
            )}
        </div>
    );
}
