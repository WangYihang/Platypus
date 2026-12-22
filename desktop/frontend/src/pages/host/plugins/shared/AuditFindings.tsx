import type { ReactNode } from "react";

import Disclosure from "@/components/Disclosure";
import Section from "@/components/Section";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { InventoryFinding, InventoryWarning } from "@/lib/api";
import { severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";

import FindingText from "../../FindingText";

const CONFIDENCE: Record<InventoryFinding["confidence"], string> = {
    high: "",
    medium: "Worked out from what was read; the host did not confirm it",
    low: "The value is an assumed default",
};

// AuditFindings lists what the rules found in a stored inventory.
export default function AuditFindings({
    audit,
    more,
}: {
    audit: { findings?: InventoryFinding[]; collected_at_unix?: number; incomplete: boolean };
    /** What a finding offers under its text. */
    more?: (f: InventoryFinding) => ReactNode;
}) {
    const findings = audit.findings ?? [];
    return (
        <Section title="Findings" aside={`From ${fromNow(new Date((audit.collected_at_unix ?? 0) * 1000))}`}>
            {findings.length === 0 ? (
                <p className="text-text-secondary">
                    The checks found nothing{audit.incomplete ? " in what could be read" : ""}.
                </p>
            ) : (
                <div className="grid gap-2">
                    {findings.map((f) => (
                        <Disclosure
                            key={f.check_id}
                            summary={
                                <>
                                    <Badge tone={severityTone(f.severity)}>{f.severity}</Badge>
                                    <span className="min-w-0 flex-1 basis-60 font-medium">{f.title}</span>
                                    {f.confidence !== "high" && (
                                        <span className="text-xs text-text-muted" title={CONFIDENCE[f.confidence]}>
                                            {f.confidence} confidence
                                        </span>
                                    )}
                                </>
                            }
                        >
                            <FindingText finding={f} />
                            {more?.(f)}
                        </Disclosure>
                    ))}
                </div>
            )}
        </Section>
    );
}

// NotCovered says what a collection does not cover, so a gap is not taken
// for a clean result.
export function NotCovered({ notes }: { notes: readonly string[] }) {
    if (notes.length === 0) return null;
    return (
        <Alert tone="warning" title="Not everything was read">
            <ul className="list-disc pl-4 text-xs">
                {notes.map((n, i) => (
                    <li key={i}>{n}</li>
                ))}
            </ul>
        </Alert>
    );
}

// Unread lists what a collection found but could not read.
export function Unread({
    warnings,
    one,
    many,
    none,
}: {
    warnings: readonly InventoryWarning[];
    one: string;
    many: string;
    none: string;
}) {
    const n = warnings.length;
    if (n === 0) return <Alert>{none}</Alert>;
    return (
        <Disclosure summary={`${n} ${n === 1 ? one : many} could not be read or understood`}>
            <ul className="grid list-disc gap-1 pl-4">
                {warnings.map((w, i) => (
                    <li key={i} className="wrap-anywhere">
                        {w.path && <span className="font-mono">{w.line ? `${w.path}:${w.line}` : w.path}: </span>}
                        {w.message}
                    </li>
                ))}
            </ul>
        </Disclosure>
    );
}

// AuditCoverage says what the rows of a stored inventory do not show, so
// that an absence is not taken for an answer. children say what was looked
// at and what was not.
export function AuditCoverage({
    audit,
    counts,
    children,
    ...unread
}: {
    audit: { warnings: readonly InventoryWarning[]; counts: Record<string, number> };
    /** What each of the audit's counts is of. */
    counts: Record<string, string>;
    children: ReactNode;
    one: string;
    many: string;
    none: string;
}) {
    const left = Object.entries(audit.counts).filter(([, n]) => n > 0);
    return (
        <Section title="Coverage">
            <div className="grid gap-3">
                <p className="text-text-secondary">{children}</p>
                {left.length > 0 && (
                    <p className="text-text-secondary">
                        Not listed: {left.map(([k, v]) => `${v} ${counts[k] ?? k.replaceAll("_", " ")}`).join(", ")}.
                    </p>
                )}
                <Unread warnings={audit.warnings} {...unread} />
            </div>
        </Section>
    );
}
