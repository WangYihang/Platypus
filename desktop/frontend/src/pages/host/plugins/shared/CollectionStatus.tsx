// CollectionStatus shows when an inventory kind was last collected,
// when it is next scheduled, the last error (#461) and what the last
// successful collection could not read (#512). The server computes
// all of it; an older server without the status route shows nothing.

import { useIsMutating, useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import Mono from "@/components/Mono";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";

import { font, palette, space } from "../../../../layout/theme";
import {
    getInventoryStatus,
    type InventoryKindStatus,
    type InventoryStatus,
    type PluginHold,
} from "../../../../lib/api";
import { capabilityMeta } from "../../../../lib/capabilities";
import { type InventoryKind, inventoryLabel } from "../../../../lib/inventoryKinds";
import { qk } from "../../../../lib/queryKeys";
import { fromNow } from "../../../../lib/time";

import { useHostContext } from "../../HostContext";
import { agentPlatform } from "../../useLatestAgent";
import AgentUpgradeNotice from "./AgentUpgradeNotice";
import { locale, t, type TextKey, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { reasonText } from "@/lib/detailText";

const COLLECTED: Record<string, TextKey> = {
    connect: "system:shared.status.collectedOnConnect",
    manual: "system:shared.status.collectedOnDemand",
    schedule: "system:shared.status.collectedOnSchedule",
    alert: "system:shared.status.collectedAfterAlert",
};

/** A time of today, to the second. */
export const clockTime = (unix: number) => new Date(unix * 1000).toLocaleTimeString(locale());

function unixFromNow(unix: number): string {
    return fromNow(new Date(unix * 1000));
}

// statusParts renders a kind's status as short phrases.
export function statusParts(
    st: InventoryKindStatus,
    intervalSeconds: number,
    online: boolean,
): string[] {
    if (st.reading_since_unix) return [t(st.waiting_task_id ? "system:shared.status.waiting" : "system:shared.status.reading", { when: clockTime(st.reading_since_unix) })];
    const parts: string[] = [];
    if (st.last_success_unix > 0) {
        const how = st.last_trigger && !st.last_error ? COLLECTED[st.last_trigger] : undefined;
        parts.push(t(how ?? "system:shared.status.collected", { when: unixFromNow(st.last_success_unix) }));
    } else if (st.last_attempt_unix === 0) {
        parts.push(t("system:shared.status.never"));
    }
    if (st.look_only) {
        parts.push(t("system:shared.status.lookOnly"));
    } else if (!st.auto_collect) {
        parts.push(t("system:shared.status.off"));
    } else if (intervalSeconds === 0) {
        parts.push(t("system:shared.status.noSchedule"));
    } else if (!online) {
        parts.push(t("system:shared.status.whenOnline"));
    } else if (st.next_run_unix > 0) {
        parts.push(
            st.next_run_unix * 1000 <= Date.now()
                ? t("system:shared.status.due")
                : t("system:shared.status.next", { when: unixFromNow(st.next_run_unix) }),
        );
    }
    return parts;
}

const LOOK_EVERY_MS = 2000;

const isBusy = (status?: InventoryStatus) =>
    !!status && (status.actions.length > 0 || [...status.kinds, ...status.reads].some((r) => r.reading_since_unix));

export function useInventoryStatus(projectID: string, hostID: string, active: boolean) {
    const queryKey = qk.inventoryStatus(projectID, hostID);
    const asked = useIsMutating({ mutationKey: queryKey }) > 0;
    return useQuery({
        queryKey,
        refetchInterval: ({ state: { data } }) => (asked || isBusy(data) ? LOOK_EVERY_MS : false),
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
    hideWarnings = false,
}: {
    projectID: string;
    hostID: string;
    kind: InventoryKind;
    active: boolean;
    // The view says itself what could not be read.
    hideWarnings?: boolean;
}) {
    const t = useT();
    const { data } = useInventoryStatus(projectID, hostID, active);
    const st = data?.kinds.find((k) => k.kind === kind);
    if (!data || !st) return null;
    if (st.held_back) {
        return (
            <HeldBackCollector
                feature={inventoryLabel(kind)}
                pluginID={st.plugin_id ?? kind}
                hold={st.held_back}
                projectID={projectID}
                hostID={hostID}
            />
        );
    }
    if (st.collector_missing) return <MissingCollector status={st} kind={kind} />;
    const parts = statusParts(st, st.interval_seconds ?? data.schedule_interval_seconds, data.online);
    return (
        <div
            aria-label={t("system:shared.status.label")}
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
                    {t(st.consecutive_failures > 1 ? "system:shared.status.failedInARow" : "system:shared.status.failed", {
                        when: unixFromNow(st.last_attempt_unix),
                        n: st.consecutive_failures,
                        error: reasonText(st.last_error),
                    })}
                </span>
            )}
            <MissingPermissions status={st} />
            {!hideWarnings && st.warnings && st.warnings.length > 0 && <CollectionWarnings warnings={st.warnings} />}
        </div>
    );
}

// CollectionWarnings lists what the last collection could not read,
// e.g. a home it was denied, so a gap is never silent.
function CollectionWarnings({ warnings }: { warnings: string[] }) {
    const t = useT();
    return (
        <div aria-label={t("system:shared.status.gaps")} style={{ color: palette.warning }}>
            <span>{t("system:shared.status.gapsBelow")}</span>
            <ul style={{ margin: 0, paddingLeft: space[4] }}>
                {warnings.map((w) => (
                    <li key={w}>{reasonText(w)}</li>
                ))}
            </ul>
        </div>
    );
}

// MissingPermissions says what the plugin was not granted, as it does not say
// itself that it could not read something.
function MissingPermissions({ status }: { status: InventoryKindStatus }) {
    const t = useT();
    const missing = status.missing_permissions;
    if (!missing?.length) return null;
    return (
        <Alert tone="warning" title={t("system:shared.notGranted.title")} action={<OpenPlugins />}>
            {t("system:shared.notGranted.why", {
                plugin: status.plugin_id,
                missing: missing.map((family) => `${capabilityMeta(family).label} (${family})`).join(t("common:comma")),
            })}
        </Alert>
    );
}

function OpenPlugins() {
    const t = useT();
    return (
        <Button asChild size="sm" variant="outline">
            <Link to="../plugins" relative="path">
                {t("system:shared.noCollector.open")}
            </Link>
        </Button>
    );
}

// MissingCollector says that nothing collects this kind on the host, and
// that what is stored stays.
function MissingCollector({ status, kind }: { status: InventoryKindStatus; kind: InventoryKind }) {
    const t = useT();
    return (
        <Alert
            tone="warning"
            title={t("system:shared.noCollector.title", { kind: inventoryLabel(kind) })}
            action={<OpenPlugins />}
        >
            <Trans
                k="system:shared.noCollector.why"
                values={{ plugin: status.plugin_id ?? kind }}
                parts={{ plugin: <Mono>{status.plugin_id ?? kind}</Mono> }}
            />
            {status.last_success_unix > 0 &&
                t("common:space") + t("system:shared.noCollector.stays", { when: unixFromNow(status.last_success_unix) })}
        </Alert>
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
    return <AgentUpgradeNotice {...props} agentID={host?.agent_id} agentVersion={host?.build_version} platform={agentPlatform(host)} />;
}
