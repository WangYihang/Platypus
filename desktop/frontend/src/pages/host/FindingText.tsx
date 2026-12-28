import { useT } from "@/i18n";

import Mono from "@/components/Mono";
import { detailText } from "@/lib/detailText";
import { findingText } from "@/lib/findingText";
import { font, palette } from "@/layout/theme";

interface Finding {
    title: string;
    finding_id?: string;
    check_id: string;
    description: string;
    evidence: string;
    remediation: string;
    references?: string[];
}

// Of these the server writes the evidence itself, a detail in each line.
const evidence = (f: Finding) =>
    /^(hardware|services|package_audit|ssh_audit)\./.test(f.check_id) ? f.evidence.split("\n").map(detailText).join("\n") : f.evidence;

// FindingText is what a security finding says: what is wrong, where, and
// what to do.
export default function FindingText({ finding }: { finding: Finding }) {
    const t = useT();
    const f = findingText(finding.finding_id ?? finding.check_id, finding);
    return (
        <>
            <DetailBlock label={t("security:details.description")} body={f.description} />
            <DetailBlock label={t("security:details.evidence")} body={evidence(f)} mono />
            <DetailBlock label={t("security:details.remediation")} body={f.remediation} />
            {f.references && f.references.length > 0 && (
                <div style={{ fontSize: font.size.xs }}>
                    <strong style={{ color: palette.textSecondary }}>
                        {t("security:details.references")}:
                    </strong>{" "}
                    {f.references.map((r, i) => (
                        <span key={`${r}-${i}`}>
                            {i > 0 ? ", " : ""}
                            {linkifyReference(r)}
                        </span>
                    ))}
                </div>
            )}
        </>
    );
}

export function DetailBlock({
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
                <span className="wrap-anywhere whitespace-pre-wrap">
                    <Mono>{body}</Mono>
                </span>
            ) : (
                <span style={{ whiteSpace: "pre-wrap" }}>{body}</span>
            )}
        </div>
    );
}

const cveRe = /^CVE-\d{4}-\d+$/;
export function linkifyReference(ref: string) {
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
