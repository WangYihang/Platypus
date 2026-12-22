import { useMemo } from "react";
import { BookOpen, Play } from "lucide-react";


import Mono from "../../../components/Mono";
import { font, palette, radius, space } from "../../../layout/theme";
import type { AuditCoverage, AuditorResult, AvailableAuditor } from "../../../lib/api";
import { Badge } from "@/components/ui/badge";
import Disclosure from "@/components/Disclosure";
import { HostActionButton } from "../HostContext";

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
                    <strong>What does this audit cover?</strong>
                    <span className="text-xs text-text-secondary">
                        {auditors.length} auditor{auditors.length === 1 ? "" : "s"}
                    </span>
                </>
            }
        >
            <p>
                Each auditor enumerates a specific source on the host —
                process environment, shell history, well-known
                credential dotfiles, database / web app config files.
                Detection of credential-shaped strings is delegated to
                the gitleaks ruleset; we handle the "where to look".
                Secrets are redacted on the agent before leaving it.
            </p>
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
    auditor,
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
                        ? `Re-run ${auditor.id}`
                        : "Auditor not applicable on this host"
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
    if (running) return <Badge tone="info">auditing…</Badge>;
    if (!applicable) return <Badge>not applicable</Badge>;
    if (!last) return <Badge>not run</Badge>;
    if (last.status === "error") {
        return (
            <Badge tone="danger" title={last.error}>
                error
            </Badge>
        );
    }
    if (last.status === "skipped") return <Badge>skipped</Badge>;
    const coverage = coverageSummary(last.coverage);
    const leaks = last.leak_count > 0 ? `${last.leak_count} leak${last.leak_count === 1 ? "" : "s"}` : "";
    if (last.status === "truncated") {
        return (
            <Badge
                tone="warning"
                title={
                    "Scan did not cover the whole scope; not a clean pass." + (coverage ? `\n${coverage}` : "")
                }
            >
                {leaks ? `incomplete, ${leaks}` : "incomplete"}
            </Badge>
        );
    }
    return (
        <Badge tone={leaks ? "warning" : "success"} title={coverage}>
            {leaks || "clean"}
        </Badge>
    );
}

// coverageSummary renders the plugin's coverage counters as a tooltip.
// Returns undefined when the plugin reported none (older plugins).
function coverageSummary(c: AuditCoverage | undefined): string | undefined {
    if (!c) return undefined;
    const lines: string[] = [];
    const n = (v: number | undefined) => v ?? 0;
    if (n(c.derived_dirs_found) > 0) {
        let s = `App dirs from evidence: ${n(c.derived_dirs_scanned)}/${n(c.derived_dirs_found)} scanned`;
        if (n(c.derived_dirs_unreadable) > 0) s += `, ${n(c.derived_dirs_unreadable)} unreadable`;
        lines.push(s);
    }
    if (n(c.roots_total) > 0) lines.push(`Roots: ${n(c.roots_scanned)}/${n(c.roots_total)} scanned`);
    const dirBits: string[] = [];
    if (n(c.dirs_scanned) > 0) dirBits.push(`${n(c.dirs_scanned)} scanned`);
    if (n(c.dirs_excluded) > 0) dirBits.push(`${n(c.dirs_excluded)} excluded`);
    if (n(c.dirs_git_stopped) > 0) dirBits.push(`${n(c.dirs_git_stopped)} git checkouts`);
    if (n(c.dirs_truncated) > 0) dirBits.push(`${n(c.dirs_truncated)} truncated`);
    if (n(c.dirs_unreadable) > 0) dirBits.push(`${n(c.dirs_unreadable)} unreadable`);
    if (n(c.dirs_depth_limited) > 0) dirBits.push(`${n(c.dirs_depth_limited)} depth-limited`);
    if (dirBits.length > 0) lines.push(`Dirs: ${dirBits.join(", ")}`);
    if (n(c.files_scanned) > 0) lines.push(`Files read: ${n(c.files_scanned)}`);
    if (n(c.processes_total) > 0) {
        let s = `Processes: ${n(c.processes_scanned)}/${n(c.processes_total)} scanned`;
        if (n(c.processes_skipped) > 0) s += `, ${n(c.processes_skipped)} skipped`;
        lines.push(s);
    }
    if (n(c.segments) > 1) lines.push(`Segments: ${n(c.segments)}`);
    for (const note of c.notes ?? []) lines.push(note);
    return lines.length > 0 ? lines.join("\n") : undefined;
}

export default CoveragePanel;
