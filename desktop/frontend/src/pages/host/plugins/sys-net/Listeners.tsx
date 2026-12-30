import { useMemo } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { type HostListeners, type Listener, listHostListeners } from "@/lib/api";
import { written } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";
import { systemOf } from "@/lib/hostSystem";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { RedactionNotice } from "../shared/InventoryNotice";
import LiveTable, { type LiveRows } from "../shared/LiveTable";
import { MetaStrip, useRefreshInterval } from "../shared/MetaStrip";
import ListenerDetails from "./ListenerDetails";
import { addressColumns, listenerColumns } from "./listenerColumns";
import { useT } from "@/i18n";

const FILTERS = ["protocol", "exposure", "user"];
const BY_PORT = { id: "port", desc: false };
const REFRESH_MS = 15_000;

// Listeners shows what the host listens on now and the process, service
// and container behind each port.
export default function Listeners({ projectID, hostID, agentID, pluginID, hostOS, active }: PluginUIProps) {
    const t = useT();
    const { host } = useHostContext();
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
    const columns = useMemo(() => (owners ? listenerColumns(t) : addressColumns(t)), [t, owners]);
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />
            {answer && <Missing answer={answer} os={hostOS} lookOnly={host.look_only} />}
            <RedactionNotice redaction={answer?.redaction} masked={answer?.masked_values} />
            <LiveTable<Listener>
                id="listeners"
                noun="listener"
                state={state}
                columns={columns}
                data={data}
                query={query}
                rowID={(l) => `${l.protocol} ${l.address} ${l.port}`}
                search={t(owners ? "system:network.searchListeners" : "system:network.searchAddresses")}
                partNote={({ rows }) => t("system:network.part", { n: written(rows.length) })}
                detail={owners ? (l) => <ListenerDetails listener={l} /> : undefined}
                empty={<StateView state="empty" title={t("system:network.noListeners")} />}
            />
        </div>
    );
}

// Missing says why a listener may be without a process.
function Missing({ answer, os, lookOnly }: { answer: HostListeners; os: string; lookOnly: boolean }) {
    const t = useT();
    const why = [];
    if (!answer.owners_supported) {
        why.push(
            systemOf(os).linux
                ? t("system:network.missing.updatePlugin")
                : t("system:network.missing.onlyLinux"),
        );
    }
    if (answer.unreadable_processes > 0) {
        why.push(t(lookOnly ? "system:network.missing.lookOnly" : "system:network.missing.unreadable", { count: answer.unreadable_processes }));
    }
    if (answer.owners_limited) why.push(t("system:network.missing.tooMany"));
    return why.length > 0 && <Alert>{why.join(t("common:space"))}</Alert>;
}
