import { useMemo } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import type { CompleteColumn } from "@/components/DataTable";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { type HostListeners, type Listener, listHostListeners } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import { RedactionNotice } from "../shared/InventoryNotice";
import LiveTable, { type LiveRows } from "../shared/LiveTable";
import { MetaStrip, useRefreshInterval } from "../shared/MetaStrip";
import ListenerDetails from "./ListenerDetails";
import { ADDRESS_COLUMNS, LISTENER_COLUMNS } from "./listenerColumns";

const FILTERS = LISTENER_COLUMNS.filter((c) => c.filter).map((c) => c.id);
const BY_PORT = { id: "port", desc: false };
const REFRESH_MS = 15_000;

// Listeners shows what the host listens on now and the process, service
// and container behind each port.
export default function Listeners({ projectID, hostID, agentID, pluginID, hostOS, active }: PluginUIProps) {
    const { effectiveMs, chooseInterval } = useRefreshInterval(pluginID, agentID, REFRESH_MS);
    const state = useTableState(FILTERS, BY_PORT);
    const query = useQuery({
        queryKey: qk.hostListeners(projectID, hostID),
        queryFn: () => listHostListeners(projectID, hostID),
        enabled: active,
        placeholderData: keepPreviousData,
        refetchInterval: active && effectiveMs > 0 && effectiveMs,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const answer = query.data;
    const data = useMemo(
        (): LiveRows<Listener> | undefined => answer && { rows: answer.listeners, of: answer.incomplete ? "unknown" : undefined },
        [answer],
    );
    // Without owners there is nothing to say in the other columns.
    const owners = answer?.owners_supported !== false;
    const columns: readonly CompleteColumn<Listener>[] = owners ? LISTENER_COLUMNS : ADDRESS_COLUMNS;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                isFetching={query.isFetching}
                onRefresh={() => void query.refetch()}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />
            {answer && <Missing answer={answer} os={hostOS} />}
            <RedactionNotice redaction={answer?.redaction} masked={answer?.masked_values} />
            <LiveTable<Listener>
                id="listeners"
                noun="listener"
                state={state}
                columns={columns}
                data={data}
                query={query}
                rowID={(l) => `${l.protocol} ${l.address} ${l.port}`}
                search={owners ? "Search port, address, process, service or container" : "Search port or address"}
                partNote={({ rows }) =>
                    `The host listens on more than these ${rows.length.toLocaleString("en-US")}. They cannot be searched, sorted or filtered.`
                }
                detail={owners ? (l) => <ListenerDetails listener={l} /> : undefined}
                empty={<StateView state="empty" title="No listening sockets" />}
            />
        </div>
    );
}

// Missing says why a listener may be without a process.
function Missing({ answer, os }: { answer: HostListeners; os: string }) {
    const why = [];
    if (!answer.owners_supported) {
        why.push(
            os === "darwin" || os === "windows"
                ? "Which process listens is only known on Linux."
                : "Update the plugin sys-net-linux to see which process listens.",
        );
    }
    if (answer.unreadable_processes > 0) {
        why.push(`The agent may not look into ${answer.unreadable_processes} processes, so a port may lack its process. As root it can.`);
    }
    if (answer.owners_limited) why.push("The host has too many open files to look at all, so a port may lack its process.");
    return why.length > 0 && <Alert>{why.join(" ")}</Alert>;
}
