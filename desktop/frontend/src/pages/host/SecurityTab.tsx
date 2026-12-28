import { Button } from "@/components/ui/button";
import { useCallback, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
    AlertTriangle,
    BookOpen,
    CheckCircle2,
    ChevronDown,
    ChevronRight,
    MinusCircle,
    RefreshCw,
    Shield,
    XCircle,
} from "lucide-react";
import { useT, word } from "@/i18n";
import { checkText, findingText } from "@/lib/findingText";

import Mono from "../../components/Mono";
import { font, palette, radius, space } from "../../layout/theme";
import {
    AvailableCheck,
    type Host,
    HostSecurityScan,
    SecurityCheckResult,
    SecurityFinding,
    Severity,
    SeverityCounts,
    getHostSecurityScan,
    listAvailableChecks,
    rescanHost,
} from "../../lib/api";
import { ApiError } from "../../lib/apiError";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";


import {
    MetaStrip,
    useRefreshInterval,
} from "./plugins/shared/MetaStrip";

import StateView from "@/components/StateView";
import { Spinner } from "@/components/ui/spinner";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import Disclosure from "@/components/Disclosure";

import FindingText, { DetailBlock, linkifyReference } from "./FindingText";
import { HostActionButton, useHostContext } from "./HostContext";
import { ScanError, ScanRunning, useScan } from "./useScan";
import AgentUpgradeNotice from "./plugins/shared/AgentUpgradeNotice";
import { agentPlatform } from "./useLatestAgent";

interface Props {
    projectID: string;
    hostID: string;
    agentID: string;
    active: boolean;
}

// Persistence key for the scan-refetch-interval picker. Default
// "Off"; rescans are explicit so we don't poll by default.
const SECURITY_REFRESH_KEY = "builtin-security";

// The plugins with the checks (SecurityPluginID in internal/resumable).
const PLUGIN = "com.platypus.sys-security";
const WINDOWS_PLUGIN = "com.platypus.sys-security-windows";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low", "info"];

// The state of a check: not_run was never run, running is under way, pass and findings are
// results, skipped did not apply in the last scan, error could not read its data,
// not_applicable does not apply to this host.
type RowStatus =
    | "not_run"
    | "running"
    | "pass"
    | "findings"
    | "skipped"
    | "error"
    | "not_applicable";

interface RowModel {
    id: string;
    category: string;
    applicable: boolean;
    status: RowStatus;
    elapsedMs?: number;
    error?: string;
    findingCount: number;
    findings: SecurityFinding[];
}

/** The scan of the host, and what is read again after it. */
function useSecurityScan({ projectID, hostID, agentID, active }: Props, host?: Host) {
    const queryClient = useQueryClient();
    const onDone = useCallback(() => {
        for (const queryKey of [
            qk.hostSecurityScan(projectID, hostID),
            qk.hostSecurityScans(projectID, hostID, 10),
            // The scan reads the inventory again, and its problems are among the checks.
            qk.hostSecurityChecks(projectID, hostID),
            qk.hostSSHAudit(projectID, hostID),
            qk.inventoryStatus(projectID, hostID),
            qk.hosts(projectID),
            qk.host(projectID, hostID),
            ["projectSecurityFindings", projectID],
        ]) {
            void queryClient.invalidateQueries({ queryKey });
        }
    }, [queryClient, projectID, hostID]);
    return useScan(
        { projectID, agentID, pluginID: host?.os === "windows" ? WINDOWS_PLUGIN : PLUGIN, method: "security_scan", active },
        "check_ids",
        (opts: { check_ids?: string[] }) => rescanHost(projectID, hostID, opts),
        onDone,
    );
}

// The security checks of a host: all that the agent has, also before the first scan, with
// the results of the last one. Running a single check keeps the results of the others, and
// only that row shows as running.
export default function SecurityTab({
    projectID,
    hostID,
    agentID,
    active,
}: Props) {
    const t = useT();
    const { host } = useHostContext();

    const { effectiveMs, chooseInterval } = useRefreshInterval(
        SECURITY_REFRESH_KEY,
        agentID,
        0,
    );

    const checksQuery = useQuery({
        queryKey: qk.hostSecurityChecks(projectID, hostID),
        queryFn: () => listAvailableChecks(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
    });

    const scanQuery = useQuery({
        queryKey: qk.hostSecurityScan(projectID, hostID),
        queryFn: () => getHostSecurityScan(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
        refetchInterval:
            active && effectiveMs > 0 ? effectiveMs : false,
    });

    const rescan = useSecurityScan({ projectID, hostID, agentID, active }, host);
    const scan = scanQuery.data;
    const available = checksQuery.data;

    const rows = buildRows(available, scan, rescan.only);

    const isAnyRunning = rescan.busy;

    // First-load state: no checklist source available yet (agent
    // offline + never scanned). Show the placeholder empty state with
    // a single "Run scan" button — the agent doesn't have to be
    // online to display this; the click path will surface its own
    // error if the agent isn't reachable when triggered.
    const tooOld = checksQuery.error instanceof ApiError && checksQuery.error.code === "needs_agent_upgrade";
    const noChecklist = !tooOld && (rows.length === 0) && !checksQuery.isFetching && !scanQuery.isFetching;

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <Header
                scan={scan}
                isAnyRunning={isAnyRunning}
                onRescanAll={() => rescan.start({})}
            />

            <MetaStrip
                dataUpdatedAt={scanQuery.dataUpdatedAt}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />

            <InlineError error={scanQuery.error} onRetry={() => void scanQuery.refetch()} />
            <ScanError error={rescan.error} what={t("security:errors.scanFailed")} feature={t("layout:views.security")} of={rescan.of} />
            <ScanRunning job={rescan.running} />

            {tooOld && (
                <AgentUpgradeNotice
                    feature={t("layout:views.security")}
                    pluginID={WINDOWS_PLUGIN}
                    projectID={projectID}
                    hostID={hostID}
                    agentID={agentID}
                    agentVersion={host?.build_version}
                    platform={agentPlatform(host)}
                />
            )}

            {noChecklist && (
                <StateView state="empty"
                    icon={<Shield />}
                    title={t("security:neverScanned")}
                    description={t("security:neverScannedHint")}
                    action={
                        <HostActionButton
                needs="hosts:scan"
                            type="button"
                            size="sm"
                            onClick={() => rescan.start({})}
                            loading={isAnyRunning}
                        >
                            {t("security:rescan.first")}
                        </HostActionButton>
                    }
                />
            )}

            {available && available.length > 0 && (
                <CoveragePanel checks={available} />
            )}

            {rows.length > 0 && (
                <Checklist
                    rows={rows}
                    onRerunOne={(id) => rescan.start({ check_ids: [id] })}
                    isAnyRunning={isAnyRunning}
                />
            )}
        </div>
    );
}

// CoveragePanel renders the full set of registered checks grouped
// by category, with each entry expandable to show its description
// and references. Collapsed by default to keep the per-host view
// from feeling cluttered; the "What do we check?" trigger expands
// it on demand. Honest scope-note at the top so operators
// immediately see this is not a CIS replacement.
function CoveragePanel({ checks }: { checks: AvailableCheck[] }) {
    const t = useT();

    const grouped = useMemo(() => {
        const map = new Map<string, AvailableCheck[]>();
        for (const c of checks) {
            const arr = map.get(c.category) ?? [];
            arr.push(c);
            map.set(c.category, arr);
        }
        // Stable order: render categories alphabetically; within a
        // category render check ids alphabetically.
        return Array.from(map.entries())
            .sort((a, b) => a[0].localeCompare(b[0]))
            .map(([cat, items]) => [
                cat,
                items.slice().sort((a, b) => a.id.localeCompare(b.id)),
            ] as const);
    }, [checks]);

    return (
        <Disclosure
            summary={
                <>
                    <BookOpen className="size-3.5 text-info" />
                    <strong>{t("security:coverage.heading")}</strong>
                    <span className="text-xs text-text-secondary">
                        {t("security:coverage.totalChecks", { count: checks.length })}
                    </span>
                </>
            }
        >
            <p>{t("security:coverage.intro")}</p>
            <Alert tone="warning" title={t("security:coverage.scopeNote")}>
                {t("security:coverage.scopeBody")}
            </Alert>
            {grouped.map(([category, items]) => (
                <CoverageGroup key={category} category={category} items={items} />
            ))}
        </Disclosure>
    );
}

function CoverageGroup({
    category,
    items,
}: {
    category: string;
    items: AvailableCheck[];
}) {
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
            <span
                style={{
                    fontSize: font.size.xs,
                    fontWeight: 600,
                    textTransform: "uppercase",
                    color: palette.textMuted,
                    letterSpacing: 0.4,
                }}
            >
                {word("security:category", category)}
            </span>
            <div style={{ display: "flex", flexDirection: "column", gap: space[1] }}>
                {items.map((c) => (
                    <CoverageRow key={c.id} c={c} />
                ))}
            </div>
        </div>
    );
}

function CoverageRow({ c: sent }: { c: AvailableCheck }) {
    const t = useT();
    const c = checkText(sent.id, sent);
    const references = c.references ?? [];
    return (
        <Disclosure
            summary={
                <>
                    <Mono>{c.id}</Mono>
                    <span className="flex-1 text-xs text-text-secondary">{c.title}</span>
                    <span className={c.applicable ? "text-xs text-success" : "text-xs text-text-muted"}>
                        {c.applicable ? t("security:coverage.applicable") : t("security:coverage.notApplicable")}
                    </span>
                </>
            }
        >
            {(c.description || references.length > 0) && (
                <>
                    {c.description && <span className="whitespace-pre-wrap">{c.description}</span>}
                    {references.length > 0 && (
                        <div>
                            <strong className="text-text-muted">{t("security:coverage.referencesLabel")}:</strong>{" "}
                            {references.map((r, n) => (
                                <span key={`${r}-${n}`}>
                                    {n > 0 ? ", " : ""}
                                    {linkifyReference(r)}
                                </span>
                            ))}
                        </div>
                    )}
                </>
            )}
        </Disclosure>
    );
}

// --- Checklist components ----------------------------------------------------

function Header({
    scan,
    isAnyRunning,
    onRescanAll,
}: {
    scan: HostSecurityScan | null | undefined;
    isAnyRunning: boolean;
    onRescanAll: () => void;
}) {
    const t = useT();
    const scannedAt =
        scan?.started_at_unix ? new Date(scan.started_at_unix * 1000) : null;

    return (
        <div
            style={{
                display: "flex",
                gap: space[3],
                alignItems: "center",
                flexWrap: "wrap",
            }}
        >
            {/* Zeros before the first scan would say that nothing was found. */}
            {scan && <SeverityChips counts={scan.severity_counts} />}
            <span style={{ flex: 1 }} />
            <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                {scannedAt ? t("security:lastScanned", { when: fromNow(scannedAt) }) : "—"}
            </span>
            <HostActionButton
                needs="hosts:scan"
                type="button"
                size="sm"
                variant="default"
                onClick={onRescanAll}
                loading={isAnyRunning}
            >
                {scan && <RefreshCw />}
                {isAnyRunning ? t("security:rescan.running") : scan ? t("security:checklist.rerunAll") : t("security:checklist.runAll")}
            </HostActionButton>
        </div>
    );
}

function SeverityChips({ counts }: { counts: SeverityCounts }) {
    const t = useT();
    return (
        <div style={{ display: "inline-flex", gap: space[2], flexWrap: "wrap" }}>
            {SEVERITIES.map((s) => (
                <Badge key={s} tone={counts[s] > 0 ? severityTone(s) : "neutral"}>
                    {t(`security:severity.${s}`)} {counts[s]}
                </Badge>
            ))}
        </div>
    );
}

function Checklist({
    rows,
    onRerunOne,
    isAnyRunning,
}: {
    rows: RowModel[];
    onRerunOne: (id: string) => void;
    isAnyRunning: boolean;
}) {
    const t = useT();
    return (
        <div
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                overflow: "hidden",
            }}
        >
            <div
                style={{
                    padding: `${space[2]} ${space[3]}`,
                    borderBottom: `1px solid ${palette.border}`,
                    fontSize: font.size.xs,
                    color: palette.textSecondary,
                }}
            >
                <strong style={{ color: palette.textPrimary, fontSize: font.size.sm }}>
                    {t("security:checklist.heading")}
                </strong>
                <span style={{ marginLeft: space[2] }}>{t("security:checklist.subheading")}</span>
            </div>
            <div>
                {rows.map((row) => (
                    <ChecklistRow
                        key={row.id}
                        row={row}
                        onRerun={() => onRerunOne(row.id)}
                        rerunDisabled={isAnyRunning || !row.applicable}
                    />
                ))}
            </div>
        </div>
    );
}

function ChecklistRow({
    row,
    onRerun,
    rerunDisabled,
}: {
    row: RowModel;
    onRerun: () => void;
    rerunDisabled: boolean;
}) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const expandable = row.findings.length > 0 || (row.error && row.error !== "");

    return (
        <>
            <div
                onClick={() => expandable && setOpen((v) => !v)}
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[3],
                    padding: `${space[2]} ${space[3]}`,
                    borderBottom: `1px solid ${palette.border}`,
                    cursor: expandable ? "pointer" : "default",
                    opacity: row.applicable ? 1 : 0.55,
                }}
            >
                {/* The click does what one anywhere on the row does. */}
                <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-expanded={open}
                    aria-label={t("common:table.details")}
                    className={expandable ? undefined : "invisible"}
                >
                    {expandable ? (
                        open ? (
                            <ChevronDown className="size-3.5" />
                        ) : (
                            <ChevronRight className="size-3.5" />
                        )
                    ) : null}
                </Button>
                <span className="shrink-0">
                    <StatusIcon status={row.status} />
                </span>
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="flex flex-wrap items-center gap-2 wrap-anywhere">
                        <Mono size="sm">{row.id}</Mono>
                        <Badge>{word("security:category", row.category)}</Badge>
                        {!row.applicable && (
                            <span className="text-xs text-text-muted">
                                {t("security:checklist.notApplicable")}
                            </span>
                        )}
                    </span>
                    <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                        <StatusLabel row={row} />
                        {row.elapsedMs != null && row.status !== "running" && (
                            <span style={{ marginLeft: space[2], color: palette.textMuted }}>
                                {row.elapsedMs}ms
                            </span>
                        )}
                    </span>
                </span>
                <HostActionButton
                needs="hosts:scan"
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    onClick={(e) => {
                        e.stopPropagation();
                        onRerun();
                    }}
                    disabled={rerunDisabled} loading={row.status === "running"}
                    title={t("security:checklist.rerunOne")}
                    aria-label={t("security:checklist.rerunOne")}
                >
                    <RefreshCw className="size-3.5" />
                </HostActionButton>
            </div>
            {open && expandable && (
                <div
                    style={{
                        background: palette.surfaceHover,
                        borderBottom: `1px solid ${palette.border}`,
                        padding: `${space[3]} ${space[5]}`,
                        display: "flex",
                        flexDirection: "column",
                        gap: space[3],
                    }}
                >
                    {row.error && (
                        <DetailBlock label={t("security:details.description")} body={row.error} />
                    )}
                    {row.findings.map((f) => (
                        <FindingDetail key={f.id} f={f} />
                    ))}
                </div>
            )}
        </>
    );
}

function StatusIcon({ status }: { status: RowStatus }) {
    switch (status) {
        case "running":
            return <Spinner className="text-info" />;
        case "pass":
            return <CheckCircle2 className="size-4" style={{ color: palette.success }} />;
        case "findings":
            return <AlertTriangle className="size-4" style={{ color: palette.warning }} />;
        case "skipped":
        case "not_applicable":
            return <MinusCircle className="size-4" style={{ color: palette.textMuted }} />;
        case "error":
            return <XCircle className="size-4" style={{ color: palette.danger }} />;
        default:
            return (
                <span
                    className="block"
                    style={{
                        width: 16,
                        height: 16,
                        borderRadius: radius.pill,
                        border: `1px solid ${palette.border}`,
                    }}
                />
            );
    }
}

function StatusLabel({ row }: { row: RowModel }) {
    const t = useT();
    switch (row.status) {
        case "running":
            return <>{t("security:checklist.statusRunning")}</>;
        case "pass":
            return <>{t("security:checklist.statusPass")}</>;
        case "findings":
            return <>{t("security:checklist.statusFindings", { count: row.findingCount })}</>;
        case "skipped":
            return <>{t("security:checklist.statusSkipped")}</>;
        case "error":
            return <>{t("security:checklist.statusError")}</>;
        case "not_applicable":
            return <>{t("security:checklist.statusSkipped")}</>;
        default:
            return <>{t("security:checklist.statusNotRun")}</>;
    }
}

function FindingDetail({ f }: { f: SecurityFinding }) {
    const t = useT();
    return (
        <div
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                padding: `${space[2]} ${space[3]}`,
                display: "flex",
                flexDirection: "column",
                gap: space[2],
                fontSize: font.size.sm,
            }}
        >
            <div style={{ display: "inline-flex", alignItems: "center", gap: space[2] }}>
                <Badge tone={severityTone(f.severity)}>{t(`security:severity.${f.severity}`)}</Badge>
                <strong>{findingText(f.finding_id, f).title}</strong>
            </div>
            <FindingText finding={f} />
        </div>
    );
}

// Joins the checks that the agent has, the results of the last scan and the ones that run
// now. When the agent is offline the scan names the checks; without either there are no
// rows.
function buildRows(
    available: AvailableCheck[] | null | undefined,
    scan: HostSecurityScan | null | undefined,
    runningSet: Set<string>,
): RowModel[] {
    const checkResults = new Map<string, SecurityCheckResult>();
    if (scan?.checks) {
        for (const c of scan.checks) checkResults.set(c.id, c);
    }
    const findingsByCheck = new Map<string, SecurityFinding[]>();
    if (scan?.findings) {
        for (const f of scan.findings) {
            const arr = findingsByCheck.get(f.check_id) ?? [];
            arr.push(f);
            findingsByCheck.set(f.check_id, arr);
        }
    }

    // Source of "all checks": prefer the live registry; fall back to
    // whatever the persisted scan saw.
    let source: { id: string; category: string; applicable: boolean }[];
    if (available && available.length > 0) {
        source = available;
    } else if (scan?.checks && scan.checks.length > 0) {
        source = scan.checks.map((c) => ({
            id: c.id,
            category: c.category,
            applicable: c.status !== "skipped",
        }));
    } else {
        return [];
    }

    return source
        .slice()
        .sort((a, b) => a.id.localeCompare(b.id))
        .map((meta): RowModel => {
            const result = checkResults.get(meta.id);
            const findings = findingsByCheck.get(meta.id) ?? [];
            // Per-row spinners light up only on PARTIAL reruns, where
            // the targeted check ids land in `runningSet`. Full
            // re-scans signal "in flight" only via the header button
            // — flipping every row's icon during a full scan made
            // the table flicker, since the scan typically finishes
            // before the next paint.
            const running = runningSet.has(meta.id);

            let status: RowStatus;
            if (running) {
                status = "running";
            } else if (!meta.applicable) {
                status = "not_applicable";
            } else if (!result) {
                status = "not_run";
            } else if (result.status === "error") {
                status = "error";
            } else if (result.status === "skipped") {
                status = "skipped";
            } else if (findings.length > 0) {
                status = "findings";
            } else {
                status = "pass";
            }

            return {
                id: meta.id,
                category: meta.category,
                applicable: meta.applicable,
                status,
                elapsedMs: result?.elapsed_ms,
                error: result?.error,
                findingCount: findings.length,
                findings,
            };
        });
}
