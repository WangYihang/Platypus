import type { ReactNode } from "react";

import Disclosure from "@/components/Disclosure";
import Section from "@/components/Section";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { InventoryFinding } from "@/lib/api";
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
