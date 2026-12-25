import type { ReactNode } from "react";

import Disclosure from "@/components/Disclosure";
import Section from "@/components/Section";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { InventoryFinding, InventoryWarning } from "@/lib/api";
import { findingText } from "@/lib/findingText";
import { severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";

import FindingText from "../../FindingText";
import { type TextKey, findingTexts, useT, word } from "@/i18n";
import { reasonText } from "@/lib/detailText";


// AuditFindings lists what the rules found in a stored inventory.
export default function AuditFindings({
    audit,
    more,
}: {
    audit: { findings?: InventoryFinding[]; collected_at_unix?: number; incomplete: boolean };
    /** What a finding offers under its text. */
    more?: (f: InventoryFinding) => ReactNode;
}) {
    const t = useT();
    const findings = audit.findings ?? [];
    return (
        <Section title={t("system:shared.findings.title")} aside={t("system:shared.findings.from", { when: fromNow(new Date((audit.collected_at_unix ?? 0) * 1000)) })}>
            {findings.length === 0 ? (
                <p className="text-text-secondary">
                    {t(audit.incomplete ? "system:shared.findings.noneInRead" : "system:shared.findings.none")}
                </p>
            ) : (
                <div className="grid gap-2">
                    {findings.map((f) => (
                        <Disclosure
                            key={f.check_id}
                            summary={
                                <>
                                    <Badge tone={severityTone(f.severity)}>{word("system:shared.severity", f.severity)}</Badge>
                                    <span className="min-w-0 flex-1 basis-60 font-medium">{findingText(f.check_id, f).title}</span>
                                    {f.confidence !== "high" && (
                                        <span className="text-xs text-text-muted" title={t(`system:shared.confidenceWhy.${f.confidence}`)}>
                                            {t(`system:shared.confidence.${f.confidence}`)}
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
    const t = useT();
    if (notes.length === 0) return null;
    return (
        <Alert tone="warning" title={t("system:shared.notAllRead")}>
            <ul className="list-disc pl-4 text-xs">
                {notes.map((n, i) => (
                    <li key={i}>{reasonText(n)}</li>
                ))}
            </ul>
        </Alert>
    );
}

/** What a collection looks at, in the texts of system:shared.unread and allRead. */
type LookedAt = "container" | "file" | "part" | "path" | "place" | "thing";

// Unread lists what a collection found but could not read.
export function Unread({ audit, of }: { audit: { warnings: readonly InventoryWarning[]; incomplete: boolean }; of: LookedAt }) {
    const t = useT();
    const { warnings } = audit;
    // Incomplete without a warning: NotCovered has said what is missing.
    if (warnings.length === 0 && audit.incomplete) return null;
    if (warnings.length === 0) return <Alert>{t(`system:shared.allRead.${of}`)}</Alert>;
    return (
        <Disclosure summary={t(`system:shared.unread.${of}`, { count: warnings.length })}>
            <ul className="grid list-disc gap-1 pl-4">
                {warnings.map((w, i) => (
                    <li key={i} className="wrap-anywhere">
                        {w.path && <span className="font-mono">{w.line ? `${w.path}:${w.line}` : w.path}: </span>}
                        {findingTexts("findings:warning", w.code)?.text ?? reasonText(w.message)}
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
    of,
    children,
}: {
    audit: { warnings: readonly InventoryWarning[]; counts: Record<string, number>; incomplete: boolean };
    /** The text of each of the audit's counts, with {{n}}. */
    counts: Record<string, TextKey>;
    of: LookedAt;
    children: ReactNode;
}) {
    const t = useT();
    const left = Object.entries(audit.counts).filter(([, n]) => n > 0);
    return (
        <Section title={t("system:shared.coverage")}>
            <div className="grid gap-3">
                <p className="text-text-secondary">{children}</p>
                {left.length > 0 && (
                    <p className="text-text-secondary">
                        {t("system:shared.notListed", {
                            items: left
                                .map(([k, n]) => (counts[k] ? t(counts[k], { n, count: n }) : `${n} ${k.replaceAll("_", " ")}`))
                                .join(t("system:shared.listComma")),
                        })}
                    </p>
                )}
                <Unread audit={audit} of={of} />
            </div>
        </Section>
    );
}
