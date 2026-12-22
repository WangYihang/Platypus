import { useTranslation } from "react-i18next";

import Mono from "@/components/Mono";
import { font, palette } from "@/layout/theme";

interface Finding {
    description: string;
    evidence: string;
    remediation: string;
    references?: string[];
}

// FindingText is what a security finding says: what is wrong, where, and
// what to do.
export default function FindingText({ finding: f }: { finding: Finding }) {
    const { t } = useTranslation("security");
    return (
        <>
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
