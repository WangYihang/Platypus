import Mono from "../../../components/Mono";
import { font, palette } from "../../../layout/theme";
import type { ConfigLeak } from "../../../lib/api";

import MatchCell from "./MatchCell";
import { riskTone } from "./riskTone";
import { severityTone } from "@/lib/severity";
import { Badge } from "@/components/ui/badge";
import Disclosure from "@/components/Disclosure";
import DataList from "@/components/DataList";

interface Props {
    leak: ConfigLeak;
}

// LeakRow is a single expandable row in the leaks list. The collapsed
// row is dense by design — risk chip, pattern, location, redacted
// match — so an operator can scan a long list without scrolling each
// row's full description. Expanded reveals description / remediation /
// references.
export function LeakRow({ leak }: Props) {
    return (
        <Disclosure
            summary={
                <>
                    <Badge tone={severityTone(leak.risk)}>{riskTone(leak.risk).label}</Badge>
                    <span className="font-mono text-xs whitespace-nowrap">{leak.pattern}</span>
                    <span className="min-w-0 flex-1 truncate text-xs text-text-secondary" title={leak.title}>
                        {leak.title}
                    </span>
                    <span className="max-w-70 truncate font-mono text-xs text-text-muted" title={leak.location}>
                        {leak.location}
                    </span>
                    <MatchCell value={leak.match} />
                </>
            }
        >
            {leak.description && <Section label="Description">{leak.description}</Section>}
            {leak.remediation && <Section label="Remediation">{leak.remediation}</Section>}
            <DataList
                items={[
                    { label: "Auditor", value: <Mono>{leak.auditor_id}</Mono> },
                    { label: "Category", value: <Mono>{leak.category}</Mono> },
                    { label: "Leak ID", value: <Mono>{leak.leak_id}</Mono> },
                ]}
            />
            {leak.references && leak.references.length > 0 && (
                <Section label="References">
                    <ul className="list-disc pl-4">
                        {leak.references.map((r) => (
                            <li key={r}>{r}</li>
                        ))}
                    </ul>
                </Section>
            )}
        </Disclosure>
    );
}

function Section({
    label,
    children,
}: {
    label: string;
    children: React.ReactNode;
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
                {label}
            </div>
            <div>{children}</div>
        </div>
    );
}

export default LeakRow;
