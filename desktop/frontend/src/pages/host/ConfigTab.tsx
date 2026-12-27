import { useCallback, useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";


import ResumableJobsPanel from "@/components/ResumableJobsPanel";
import { space } from "../../layout/theme";
import {
    AuditorResult,
    AvailableAuditor,
    HostConfigAudit,
    getHostConfigAudit,
    listAvailableAuditors,
    reauditHost,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";

import CoveragePanel from "./config/CoveragePanel";
import Header from "./config/Header";
import LeaksList from "./config/LeaksList";
import {
    MetaStrip,
    useRefreshInterval,
} from "./plugins/shared/MetaStrip";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import { HostActionButton, useWhyNot } from "./HostContext";
import { ScanError, useScan } from "./useScan";
import { useT } from "@/i18n";

interface Props {
    projectID: string;
    hostID: string;
    agentID: string;
    active: boolean;
}

// Persistence key for the audit-refresh-interval picker. Default
// "Off" since rescans are explicit; operator can opt into polling
// when watching for a rescan triggered from elsewhere.
const CONFIG_REFRESH_KEY = "builtin-config";

// The audit runs as a resumable job: long ones are split into segments (#404).
const CONFIG_AUDIT_PLUGIN_ID = "com.platypus.sys-config-audit";

// The audit for secrets in configuration files. The list of auditors comes from the agent,
// or from the last audit when it is offline. A run of one auditor is merged into that by
// the server. Nothing is asked while the tab is hidden.
export function ConfigTab({ projectID, hostID, agentID, active }: Props) {
    const t = useT();
    const queryClient = useQueryClient();

    // Off by default — auditQuery is just a DB fetch of the cached
    // result. Operators who care about a rescan triggered elsewhere
    // can flip the interval picker on.
    const { effectiveMs, chooseInterval } = useRefreshInterval(
        CONFIG_REFRESH_KEY,
        agentID,
        0,
    );

    const auditorsQuery = useQuery({
        queryKey: qk.hostConfigAuditors(projectID, hostID),
        queryFn: () => listAvailableAuditors(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
        // The agent may genuinely be offline — null is a valid result
        // shape, not an error to retry forever on.
        retry: false,
    });

    const auditQuery = useQuery({
        queryKey: qk.hostConfigAudit(projectID, hostID),
        queryFn: () => getHostConfigAudit(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
        refetchInterval:
            active && effectiveMs > 0 ? effectiveMs : false,
    });

    const onDone = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: qk.hostConfigAudit(projectID, hostID) });
        void queryClient.invalidateQueries({
            queryKey: qk.hostConfigAudits(projectID, hostID, 10),
        });
        void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
    }, [queryClient, projectID, hostID]);
    const reaudit = useScan(
        { projectID, agentID, pluginID: CONFIG_AUDIT_PLUGIN_ID, method: "config_audit", active },
        "auditor_ids",
        (opts: { auditor_ids?: string[] }) => reauditHost(projectID, hostID, opts),
        onDone,
    );

    // A schedule is a generic plugin call that runs an audit.
    const whyNotRun = useWhyNot("rpc:invoke", "hosts:scan");
    const whyNotStop = useWhyNot("rpc:invoke");

    const audit = auditQuery.data;
    const auditors = useDerivedAuditors(auditorsQuery.data, audit);

    // Map of auditor id -> last AuditorResult, used by CoveragePanel
    // for the per-row status badge.
    const lastResults = useMemo(() => {
        const map = new Map<string, AuditorResult>();
        if (audit) {
            for (const a of audit.auditors ?? []) {
                map.set(a.id, a);
            }
        }
        return map;
    }, [audit]);

    const isAnyRunning = reaudit.busy;
    const hasNeverAudited =
        !audit && !auditQuery.isLoading && !auditQuery.isFetching;

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <Header
                audit={audit}
                isAnyRunning={isAnyRunning}
                onReauditAll={() => reaudit.start({})}
            />

            <MetaStrip
                dataUpdatedAt={auditQuery.dataUpdatedAt}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />

            <ResumableJobsPanel
                projectID={projectID}
                agentID={agentID}
                pluginID={CONFIG_AUDIT_PLUGIN_ID}
                method="config_audit"
                title={t("host:config.background")}
                active={active}
                whyNotRun={whyNotRun}
                whyNotStop={whyNotStop}
            />

            <InlineError error={auditQuery.error} onRetry={() => void auditQuery.refetch()} />
            <ScanError error={reaudit.error} what={t("host:config.failed")} feature={t("layout:views.config")} of={reaudit.of} />

            {hasNeverAudited && auditors.length === 0 && (
                <StateView state="empty"
                    icon={<KeyRound />}
                    title={t("host:config.never")}
                    description={t("host:config.neverHint")}
                    action={
                        <HostActionButton
                needs="hosts:scan"
                            type="button"
                            size="sm"
                            onClick={() => reaudit.start({})}
                            loading={isAnyRunning}
                        >
                            {t("host:config.runFirst")}
                        </HostActionButton>
                    }
                />
            )}

            {auditors.length > 0 && (
                <CoveragePanel
                    auditors={auditors}
                    lastResults={lastResults}
                    runningSet={reaudit.only}
                    isAnyRunning={isAnyRunning}
                    onRerun={(id) => reaudit.start({ auditor_ids: [id] })}
                />
            )}

            {audit && <LeaksList leaks={audit.leaks ?? []} />}
        </div>
    );
}

// useDerivedAuditors prefers the live agent's auditor list; if the
// agent is offline (auditorsQuery returned null), falls back to
// synthesising minimal AvailableAuditor entries from the persisted
// audit's auditors[] array so the coverage panel still renders.
function useDerivedAuditors(
    live: AvailableAuditor[] | null | undefined,
    audit: HostConfigAudit | null | undefined,
): AvailableAuditor[] {
    return useMemo(() => {
        if (live && live.length > 0) return live;
        if (!audit?.auditors) return [];
        return audit.auditors.map((a) => ({
            id: a.id,
            category: a.category,
            applicable: a.status !== "skipped",
        }));
    }, [live, audit]);
}

export default ConfigTab;
