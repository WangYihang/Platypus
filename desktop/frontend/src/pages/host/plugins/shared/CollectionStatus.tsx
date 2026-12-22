// CollectionStatus shows when an inventory kind was last collected,
// when it is next scheduled, the last error (#461) and what the last
// successful collection could not read (#512). The server computes
// all of it; an older server without the status route shows nothing.

import { useQuery } from "@tanstack/react-query";

import { font, palette, space } from "../../../../layout/theme";
import {
    getInventoryStatus,
    type InventoryKind,
    type InventoryKindStatus,
    type PluginHold,
} from "../../../../lib/api";
import { qk } from "../../../../lib/queryKeys";
import { fromNow } from "../../../../lib/time";

import { useHostContext } from "../../HostContext";
import AgentUpgradeNotice from "./AgentUpgradeNotice";

const FEATURES: Record<InventoryKind, string> = {
    environment: "Environment",
    command_history: "Command history",
};

const TRIGGERS: Record<string, string> = {
    connect: "on connect",
    manual: "on demand",
    schedule: "on schedule",
};

function unixFromNow(unix: number): string {
    return fromNow(new Date(unix * 1000));
}

// statusParts renders a kind's status as short phrases.
export function statusParts(
    st: InventoryKindStatus,
    intervalSeconds: number,
    online: boolean,
): string[] {
    const parts: string[] = [];
    if (st.last_success_unix > 0) {
        const how = st.last_trigger && !st.last_error ? ` ${TRIGGERS[st.last_trigger] ?? ""}` : "";
        parts.push(`Last collected ${unixFromNow(st.last_success_unix)}${how}`);
    } else if (st.last_attempt_unix === 0) {
        parts.push("Not collected yet");
    }
    if (!st.auto_collect) {
        parts.push("automatic collection is off for this host");
    } else if (intervalSeconds === 0) {
        parts.push("scheduled collection is off");
    } else if (!online) {
        parts.push("next collection when the host is online");
    } else if (st.next_run_unix > 0) {
        parts.push(
            st.next_run_unix * 1000 <= Date.now()
                ? "next collection due now"
                : `next ${unixFromNow(st.next_run_unix)}`,
        );
    }
    return parts;
}

export function useInventoryStatus(projectID: string, hostID: string, active: boolean) {
    return useQuery({
        queryKey: qk.inventoryStatus(projectID, hostID),
        queryFn: () => getInventoryStatus(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
        retry: false,
    });
}

export default function CollectionStatus({
    projectID,
    hostID,
    kind,
    active,
}: {
    projectID: string;
    hostID: string;
    kind: InventoryKind;
    active: boolean;
}) {
    const { data } = useInventoryStatus(projectID, hostID, active);
    const st = data?.kinds.find((k) => k.kind === kind);
    if (!data || !st) return null;
    if (st.held_back) {
        return (
            <HeldBackCollector
                feature={FEATURES[kind]}
                pluginID={st.plugin_id ?? kind}
                hold={st.held_back}
                projectID={projectID}
                hostID={hostID}
            />
        );
    }
    const parts = statusParts(st, data.schedule_interval_seconds, data.online);
    return (
        <div
            aria-label="Collection status"
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[1],
                color: palette.textSecondary,
                fontSize: font.size.xs,
            }}
        >
            {parts.length > 0 && <span>{parts.join(" · ")}</span>}
            {st.last_error && (
                <span style={{ color: palette.danger }}>
                    Last attempt {unixFromNow(st.last_attempt_unix)} failed
                    {st.consecutive_failures > 1 ? ` (${st.consecutive_failures} times in a row)` : ""}:{" "}
                    {st.last_error}
                </span>
            )}
            {st.warnings && st.warnings.length > 0 && <CollectionWarnings warnings={st.warnings} />}
        </div>
    );
}

// CollectionWarnings lists what the last collection could not read,
// e.g. a home it was denied, so a gap is never silent.
function CollectionWarnings({ warnings }: { warnings: string[] }) {
    return (
        <div aria-label="Not collected" style={{ color: palette.warning }}>
            <span>Not collected:</span>
            <ul style={{ margin: 0, paddingLeft: space[4] }}>
                {warnings.map((w) => (
                    <li key={w}>{w}</li>
                ))}
            </ul>
        </div>
    );
}

// HeldBackCollector is the upgrade notice for this host's agent.
function HeldBackCollector(props: {
    feature: string;
    pluginID: string;
    hold: PluginHold;
    projectID: string;
    hostID: string;
}) {
    const { host } = useHostContext();
    return <AgentUpgradeNotice {...props} agentID={host?.agent_id} agentVersion={host?.build_version} />;
}
