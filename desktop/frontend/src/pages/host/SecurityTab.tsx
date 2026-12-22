import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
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
import { useTranslation } from "react-i18next";

import Mono from "../../components/Mono";
import { font, palette, radius, space } from "../../layout/theme";
import {
    AvailableCheck,
    HostSecurityScan,
    SecurityCheckResult,
    SecurityFinding,
    Severity,
    SeverityCounts,
    getHostSecurityScan,
    listAvailableChecks,
    rescanHost,
} from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";


import {
    MetaStrip,
    useRefreshInterval,
} from "./plugins/shared/MetaStrip";

import { Button } from "@/components/ui/button";
import StateView from "@/components/StateView";
import { Spinner } from "@/components/ui/spinner";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import Disclosure from "@/components/Disclosure";

interface Props {
    projectID: string;
    hostID: string;
    agentID: string;
    active: boolean;
}

// Persistence key for the scan-refetch-interval picker. Default
// "Off"; rescans are explicit so we don't poll by default.
const SECURITY_REFRESH_KEY = "builtin-security";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low", "info"];

// Per-row status drives the icon + label on each checklist entry.
//   not_run        — never persisted + not currently scanning
//   running        — mutation in flight covering this check
//   pass           — last run was ok with zero findings
//   findings       — last run was ok with N findings
//   skipped        — last run reported the check as not applicable
//   error          — last run errored (agent could not read the data)
//   not_applicable — Applicable() = false at enumeration time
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

// SecurityTab renders the host's hardening posture as an interactive
// checklist. The data sources stack:
//
//   1. listAvailableChecks() — every checker the agent has registered,
//      whether or not it has ever run. Renders "not run yet" rows on
//      a fresh host so the operator can see what'll happen before
//      clicking.
//   2. getHostSecurityScan() — the latest persisted scan. Per-row
//      status (pass / findings / skipped / error) and findings come
//      from here.
//   3. rescanHost() — fires either the full registry or one check id.
//      Server-side merge logic keeps non-targeted findings intact, so
//      re-running ssh.config doesn't blank kernel/sysctl rows.
//
// While a mutation is in flight we mark only the *targeted* rows as
// "running" so the operator sees per-check spinners on partial reruns.
export default function SecurityTab({
    projectID,
    hostID,
    agentID,
    active,
}: Props) {
    const { t } = useTranslation("security");
    const queryClient = useQueryClient();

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

    // Track which check ids are currently running so the per-row
    // spinner only lights up on the targeted rows. `null` means
    // "all checks running" (full re-scan).
    const [runningSet, setRunningSet] = useState<Set<string> | null>(null);

    const rescan = useMutation({
        mutationFn: (vars: { check_ids?: string[] }) =>
            rescanHost(projectID, hostID, vars),
        onMutate: (vars) => {
            setRunningSet(vars.check_ids ? new Set(vars.check_ids) : null);
        },
        onSettled: () => {
            setRunningSet(new Set());
        },
        onSuccess: (fresh) => {
            queryClient.setQueryData(qk.hostSecurityScan(projectID, hostID), fresh);
            void queryClient.invalidateQueries({
                queryKey: qk.hostSecurityScans(projectID, hostID, 10),
            });
            void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
            void queryClient.invalidateQueries({
                queryKey: ["projectSecurityFindings", projectID],
            });
        },
    });

    const scan = scanQuery.data;
    const available = checksQuery.data;

    const rows = useMemo(
        () => buildRows(available, scan, runningSet),
        [available, scan, runningSet],
    );

    const counts: SeverityCounts =
        scan?.severity_counts ?? { critical: 0, high: 0, medium: 0, low: 0, info: 0 };

    const isAnyRunning = rescan.isPending;

    // First-load state: no checklist source available yet (agent
    // offline + never scanned). Show the placeholder empty state with
    // a single "Run scan" button — the agent doesn't have to be
    // online to display this; the click path will surface its own
    // error if the agent isn't reachable when triggered.
    const noChecklist = (rows.length === 0) && !checksQuery.isFetching && !scanQuery.isFetching;

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <Header
                scan={scan}
                counts={counts}
                isAnyRunning={isAnyRunning}
                onRescanAll={() => rescan.mutate({})}
            />

            <MetaStrip
                dataUpdatedAt={scanQuery.dataUpdatedAt}
                isFetching={scanQuery.isFetching}
                onRefresh={() => void scanQuery.refetch()}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            />

            <InlineError error={scanQuery.error} onRetry={() => void scanQuery.refetch()} />
            <InlineError error={rescan.error} what={t("errors.scanFailed")} />

            {noChecklist && (
                <StateView state="empty"
                    icon={<Shield />}
                    title={t("neverScanned")}
                    description={t("neverScannedHint")}
                    action={
                        <Button
                            type="button"
                            size="sm"
                            onClick={() => rescan.mutate({})}
                            loading={isAnyRunning}
                        >
                            {t("rescan.first")}
                        </Button>
                    }
                />
            )}

            {available && available.length > 0 && (
                <CoveragePanel checks={available} />
            )}

            {rows.length > 0 && (
                <Checklist
                    rows={rows}
                    onRerunOne={(id) => rescan.mutate({ check_ids: [id] })}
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
    const { t } = useTranslation("security");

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
                    <strong>{t("coverage.heading")}</strong>
                    <span className="text-xs text-text-secondary">
                        {t("coverage.totalChecks", { count: checks.length })}
                    </span>
                </>
            }
        >
            <p>{t("coverage.intro")}</p>
            <Alert tone="warning" title={t("coverage.scopeNote")}>
                {t("coverage.scopeBody")}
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
    const { t } = useTranslation("security");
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
                {t(`category.${category}`, { defaultValue: category })}
            </span>
            <div style={{ display: "flex", flexDirection: "column", gap: space[1] }}>
                {items.map((c) => (
                    <CoverageRow key={c.id} c={c} />
                ))}
            </div>
        </div>
    );
}

function CoverageRow({ c }: { c: AvailableCheck }) {
    const { t } = useTranslation("security");
    const references = c.references ?? [];
    return (
        <Disclosure
            summary={
                <>
                    <Mono>{c.id}</Mono>
                    <span className="flex-1 text-xs text-text-secondary">{c.title}</span>
                    <span className={c.applicable ? "text-xs text-success" : "text-xs text-text-muted"}>
                        {c.applicable ? t("coverage.applicable") : t("coverage.notApplicable")}
                    </span>
                </>
            }
        >
            {(c.description || references.length > 0) && (
                <>
                    {c.description && <span className="whitespace-pre-wrap">{c.description}</span>}
                    {references.length > 0 && (
                        <div>
                            <strong className="text-text-muted">{t("coverage.referencesLabel")}:</strong>{" "}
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
    counts,
    isAnyRunning,
    onRescanAll,
}: {
    scan: HostSecurityScan | null | undefined;
    counts: SeverityCounts;
    isAnyRunning: boolean;
    onRescanAll: () => void;
}) {
    const { t } = useTranslation("security");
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
            <SeverityChips counts={counts} />
            <span style={{ flex: 1 }} />
            <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                {scannedAt ? t("lastScanned", { when: fromNow(scannedAt) }) : "—"}
            </span>
            <Button
                type="button"
                size="sm"
                variant="default"
                onClick={onRescanAll}
                loading={isAnyRunning}
            >
                {scan && <RefreshCw />}
                {isAnyRunning ? t("rescan.running") : scan ? t("checklist.rerunAll") : t("checklist.runAll")}
            </Button>
        </div>
    );
}

function SeverityChips({ counts }: { counts: SeverityCounts }) {
    const { t } = useTranslation("security");
    return (
        <div style={{ display: "inline-flex", gap: space[2], flexWrap: "wrap" }}>
            {SEVERITIES.map((s) => (
                <Badge key={s} tone={counts[s] > 0 ? severityTone(s) : "neutral"}>
                    {t(`severity.${s}`)} {counts[s]}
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
    const { t } = useTranslation("security");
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
                    {t("checklist.heading")}
                </strong>
                <span style={{ marginLeft: space[2] }}>{t("checklist.subheading")}</span>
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
    const { t } = useTranslation("security");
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
                aria-expanded={expandable ? open : undefined}
            >
                <span style={{ display: "inline-flex", alignItems: "center", width: 18 }}>
                    {expandable ? (
                        open ? (
                            <ChevronDown className="size-3.5" />
                        ) : (
                            <ChevronRight className="size-3.5" />
                        )
                    ) : null}
                </span>
                <StatusIcon status={row.status} />
                <span style={{ flex: 1, display: "flex", flexDirection: "column", gap: 2 }}>
                    <span style={{ display: "inline-flex", gap: space[2], alignItems: "center" }}>
                        <Mono size="sm">{row.id}</Mono>
                        <Badge>{row.category}</Badge>
                        {!row.applicable && (
                            <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                                {t("checklist.notApplicable")}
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
                <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    onClick={(e) => {
                        e.stopPropagation();
                        onRerun();
                    }}
                    disabled={rerunDisabled} loading={row.status === "running"}
                    title={t("checklist.rerunOne")}
                    aria-label={t("checklist.rerunOne")}
                >
                    <RefreshCw className="size-3.5" />
                </Button>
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
                        <DetailBlock label={t("details.description")} body={row.error} />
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
    const { t } = useTranslation("security");
    switch (row.status) {
        case "running":
            return <>{t("checklist.statusRunning")}</>;
        case "pass":
            return <>{t("checklist.statusPass")}</>;
        case "findings":
            return <>{t("checklist.statusFindings", { count: row.findingCount })}</>;
        case "skipped":
            return <>{t("checklist.statusSkipped")}</>;
        case "error":
            return <>{t("checklist.statusError")}</>;
        case "not_applicable":
            return <>{t("checklist.statusSkipped")}</>;
        default:
            return <>{t("checklist.statusNotRun")}</>;
    }
}

function FindingDetail({ f }: { f: SecurityFinding }) {
    const { t } = useTranslation("security");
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
                <Badge tone={severityTone(f.severity)}>{t(`severity.${f.severity}`)}</Badge>
                <strong>{f.title}</strong>
            </div>
            <DetailBlock label={t("details.description")} body={f.description} />
            <DetailBlock label={t("details.evidence")} body={f.evidence} mono />
            <DetailBlock label={t("details.remediation")} body={f.remediation} />
            {f.references && f.references.length > 0 && (
                <div style={{ fontSize: font.size.xs }}>
                    <strong style={{ color: palette.textSecondary }}>
                        {t("details.references")}:
                    </strong>{" "}
                    {f.references.map((r, i) => (
                        <span key={`${r}-${i}`}>
                            {i > 0 ? ", " : ""}
                            {linkifyReference(r)}
                        </span>
                    ))}
                </div>
            )}
        </div>
    );
}

function DetailBlock({
    label,
    body,
    mono,
}: {
    label: string;
    body: string;
    mono?: boolean;
}) {
    if (!body) return null;
    return (
        <div style={{ fontSize: font.size.sm }}>
            <strong style={{ color: palette.textSecondary, fontSize: font.size.xs }}>
                {label}:
            </strong>{" "}
            {mono ? (
                <Mono>{body}</Mono>
            ) : (
                <span style={{ whiteSpace: "pre-wrap" }}>{body}</span>
            )}
        </div>
    );
}

// buildRows fuses three data sources into one displayable list:
//   - available: ListSecurityChecks RPC (ground truth for "what
//     checks exist", regardless of whether they've run)
//   - scan.checks + scan.findings: per-check last-known status +
//     findings from the persisted scan
//   - runningSet: which check ids are currently being re-scanned
//
// Precedence: an entry in `available` always wins on identity (ids,
// applicability). When the agent is offline (`available` is null)
// we degrade to deriving the row set from the persisted scan's
// checks[]; if neither source exists, we render zero rows and the
// caller surfaces the never-scanned empty state.
function buildRows(
    available: AvailableCheck[] | null | undefined,
    scan: HostSecurityScan | null | undefined,
    runningSet: Set<string> | null,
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
            const running = runningSet !== null && runningSet.has(meta.id);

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

const cveRe = /^CVE-\d{4}-\d+$/;
function linkifyReference(ref: string) {
    if (cveRe.test(ref)) {
        const url = `https://nvd.nist.gov/vuln/detail/${ref}`;
        return (
            <a
                href={url}
                target="_blank"
                rel="noreferrer"
                style={{ color: palette.info }}
            >
                {ref}
            </a>
        );
    }
    return <span>{ref}</span>;
}
