import { useMemo } from "react";
import { BookOpen, Play } from "lucide-react";


import Mono from "../../../components/Mono";
import { font, palette, radius, space } from "../../../layout/theme";
import type { AuditCoverage, AuditorResult, AvailableAuditor } from "../../../lib/api";
import { Badge } from "@/components/ui/badge";
import Disclosure from "@/components/Disclosure";
import { HostActionButton } from "../HostContext";
import { type T, useT } from "@/i18n";
import { checkText } from "@/lib/findingText";

interface Props {
    auditors: AvailableAuditor[];
    /** Most-recent per-auditor lifecycle, indexed by auditor id. Used
     *  to decorate the row with last-run status + leak count. */
    lastResults: Map<string, AuditorResult>;
    /** Set of auditor ids currently re-running (one per partial). */
    runningSet: Set<string>;
    /** True when any audit (full or partial) is in flight, used to
     *  disable per-row buttons during a full re-audit. */
    isAnyRunning: boolean;
    onRerun: (auditorID: string) => void;
}

// CoveragePanel mirrors the security tab's "What do we check?" panel.
// It enumerates every registered Auditor so the operator sees the
// scanner's capability boundary up-front (rather than inferring it
// from whatever leaks happen to surface today). Collapsed by default
// to keep the tab tight; the per-row "Run" button triggers a partial
// audit so an operator who just rotated their AWS keys can verify the
// dotfiles auditor in isolation without re-running the slow webapp
// directory walk.
export function CoveragePanel({
    auditors,
    lastResults,
    runningSet,
    isAnyRunning,
    onRerun,
}: Props) {
    const t = useT();
    const grouped = useMemo(() => {
        const map = new Map<string, AvailableAuditor[]>();
        for (const a of auditors) {
            const arr = map.get(a.category) ?? [];
            arr.push(a);
            map.set(a.category, arr);
        }
        return Array.from(map.entries())
            .sort((a, b) => a[0].localeCompare(b[0]))
            .map(
                ([cat, items]) =>
                    [
                        cat,
                        items.slice().sort((a, b) => a.id.localeCompare(b.id)),
                    ] as const,
            );
    }, [auditors]);

    return (
        <Disclosure
            summary={
                <>
                    <BookOpen className="size-3.5 text-info" />
                    <strong>{t("host:config.cover.title")}</strong>
                    <span className="text-xs text-text-secondary">
                        {t("host:config.cover.auditors", { count: auditors.length })}
                    </span>
                </>
            }
        >
            <p>{t("host:config.cover.text")}</p>
            {grouped.map(([cat, items]) => (
                <CategorySection
                    key={cat}
                    category={cat}
                    items={items}
                    lastResults={lastResults}
                    runningSet={runningSet}
                    isAnyRunning={isAnyRunning}
                    onRerun={onRerun}
                />
            ))}
        </Disclosure>
    );
}

function CategorySection({
    category,
    items,
    lastResults,
    runningSet,
    isAnyRunning,
    onRerun,
}: {
    category: string;
    items: AvailableAuditor[];
    lastResults: Map<string, AuditorResult>;
    runningSet: Set<string>;
    isAnyRunning: boolean;
    onRerun: (id: string) => void;
}) {
    return (
        <div>
            <div
                style={{
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    fontWeight: 600,
                    textTransform: "uppercase",
                    letterSpacing: 0.5,
                    marginBottom: 4,
                }}
            >
                {category}
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                {items.map((a) => (
                    <AuditorRow
                        key={a.id}
                        auditor={a}
                        last={lastResults.get(a.id)}
                        running={runningSet.has(a.id)}
                        isAnyRunning={isAnyRunning}
                        onRerun={() => onRerun(a.id)}
                    />
                ))}
            </div>
        </div>
    );
}

function AuditorRow({
    auditor: sent,
    last,
    running,
    isAnyRunning,
    onRerun,
}: {
    auditor: AvailableAuditor;
    last: AuditorResult | undefined;
    running: boolean;
    isAnyRunning: boolean;
    onRerun: () => void;
}) {
    const t = useT();
    const auditor = checkText(sent.id, sent);
    const dim = !auditor.applicable;
    return (
        <div
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[2],
                padding: `${space[1]} ${space[2]}`,
                borderRadius: radius.sm,
                opacity: dim ? 0.55 : 1,
            }}
        >
            <Mono
                style={{
                    fontSize: font.size.xs,
                    color: palette.textPrimary,
                    minWidth: 160,
                }}
            >
                {auditor.id}
            </Mono>
            <span
                style={{
                    fontSize: font.size.xs,
                    color: palette.textSecondary,
                    flex: 1,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                }}
                title={auditor.description}
            >
                {auditor.title || auditor.description || "—"}
            </span>
            <StatusBadge last={last} running={running} applicable={auditor.applicable} />
            <HostActionButton
                needs="hosts:scan"
                type="button"
                size="xs"
                variant="ghost"
                onClick={onRerun}
                disabled={isAnyRunning || !auditor.applicable} loading={running}
                title={
                    auditor.applicable
                        ? t("host:config.cover.rerun", { auditor: auditor.id })
                        : t("host:config.cover.notHere")
                }
            >
                <Play className="size-3" />
            </HostActionButton>
        </div>
    );
}

function StatusBadge({
    last,
    running,
    applicable,
}: {
    last: AuditorResult | undefined;
    running: boolean;
    applicable: boolean;
}) {
    const t = useT();
    if (running) return <Badge tone="info">{t("host:config.status.running")}</Badge>;
    if (!applicable) return <Badge>{t("host:config.status.notApplicable")}</Badge>;
    if (!last) return <Badge>{t("host:config.status.notRun")}</Badge>;
    if (last.status === "error") {
        return (
            <Badge tone="danger" title={last.error}>
                {t("host:config.status.error")}
            </Badge>
        );
    }
    if (last.status === "skipped") return <Badge>{t("host:config.status.skipped")}</Badge>;
    const coverage = coverageSummary(t, last.coverage);
    const leaks = last.leak_count > 0 ? t("host:config.leaks", { count: last.leak_count }) : "";
    if (last.status === "truncated") {
        return (
            <Badge
                tone="warning"
                title={
                    t("host:config.status.incompleteHint") + (coverage ? `\n${coverage}` : "")
                }
            >
                {leaks ? t("host:config.status.incompleteWith", { leaks }) : t("host:config.status.incomplete")}
            </Badge>
        );
    }
    return (
        <Badge tone={leaks ? "warning" : "success"} title={coverage}>
            {leaks || t("host:config.status.clean")}
        </Badge>
    );
}

// coverageSummary renders the plugin's coverage counters as a tooltip.
// Returns undefined when the plugin reported none (older plugins).
function coverageSummary(t: T, c: AuditCoverage | undefined): string | undefined {
    if (!c) return undefined;
    const lines: string[] = [];
    const n = (v: number | undefined) => v ?? 0;
    const scanned = (part: number | undefined, all: number | undefined) =>
        t("host:config.scope.scannedOf", { n: n(part), all: n(all) });
    if (n(c.derived_dirs_found) > 0) {
        const bits = [scanned(c.derived_dirs_scanned, c.derived_dirs_found)];
        if (n(c.derived_dirs_unreadable) > 0) bits.push(t("host:config.scope.unreadable", { n: n(c.derived_dirs_unreadable) }));
        lines.push(t("host:config.scope.appDirs", { parts: bits.join(t("common:comma")) }));
    }
    if (n(c.roots_total) > 0) lines.push(t("host:config.scope.roots", { parts: scanned(c.roots_scanned, c.roots_total) }));
    const dirBits: string[] = [];
    if (n(c.dirs_scanned) > 0) dirBits.push(t("host:config.scope.scanned", { n: n(c.dirs_scanned) }));
    if (n(c.dirs_excluded) > 0) dirBits.push(t("host:config.scope.excluded", { n: n(c.dirs_excluded) }));
    if (n(c.dirs_git_stopped) > 0) dirBits.push(t("host:config.scope.gitStopped", { count: n(c.dirs_git_stopped) }));
    if (n(c.dirs_truncated) > 0) dirBits.push(t("host:config.scope.truncated", { n: n(c.dirs_truncated) }));
    if (n(c.dirs_unreadable) > 0) dirBits.push(t("host:config.scope.unreadable", { n: n(c.dirs_unreadable) }));
    if (n(c.dirs_depth_limited) > 0) dirBits.push(t("host:config.scope.depthLimited", { n: n(c.dirs_depth_limited) }));
    if (dirBits.length > 0) lines.push(t("host:config.scope.dirs", { parts: dirBits.join(t("common:comma")) }));
    if (n(c.files_scanned) > 0) lines.push(t("host:config.scope.files", { n: n(c.files_scanned) }));
    if (n(c.processes_total) > 0) {
        const bits = [scanned(c.processes_scanned, c.processes_total)];
        if (n(c.processes_skipped) > 0) bits.push(t("host:config.scope.skipped", { n: n(c.processes_skipped) }));
        lines.push(t("host:config.scope.processes", { parts: bits.join(t("common:comma")) }));
    }
    if (n(c.segments) > 1) lines.push(t("host:config.scope.segments", { n: n(c.segments) }));
    for (const note of c.notes ?? []) lines.push(note);
    return lines.length > 0 ? lines.join("\n") : undefined;
}

export default CoveragePanel;
