import type { ReactNode } from "react";

import Commands from "@/components/Commands";
import DataList from "@/components/DataList";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { BackupCheck, BackupOnHost, BackupState } from "@/lib/api";
import { detailText } from "@/lib/detailText";
import { formatBytes } from "@/lib/format";
import { written } from "@/lib/nouns";

import { STATES, howLong, resultText, target, whatIsWrong } from "./backupText";

export const at = (unix: number) => <RelativeTime value={new Date(unix * 1000)} />;

export function StateBadge({ state = "none", children }: { state?: BackupState; children?: ReactNode }) {
    return <Badge tone={STATES[state]}>{children ?? word("backups:state", state)}</Badge>;
}

/** The state, whatever it is of, what is wrong, and the newest backup. */
export function BackupSummary({ backup, unit, children }: { backup: BackupOnHost; unit: boolean; children: ReactNode }) {
    const t = useT();
    const { newest_unix: newest, files: [file] = [], is_dir } = backup.result ?? {};
    const wrong = whatIsWrong(t, backup);
    return (
        <>
            <StateBadge state={backup.state} />
            <span className="min-w-0 flex-1 basis-48 wrap-anywhere">{children}</span>
            {wrong && <span className="min-w-0 wrap-anywhere">{wrong}</span>}
            {!!newest && (
                <span className="text-xs text-text-secondary">
                    <Trans
                        k={unit ? "backups:lastRun" : file && !is_dir ? "backups:newestSize" : "backups:newest"}
                        values={{ size: formatBytes(file?.size) }}
                        parts={{ time: at(newest) }}
                    />
                </span>
            )}
        </>
    );
}

/** What a check looks for, and with a result what it found on a host. */
export function BackupFacts({ check, backup, scope }: { check: BackupCheck; backup?: BackupOnHost; scope?: ReactNode }) {
    const t = useT();
    const { detail, message, files = [], matched, links, usual_size: usual, is_dir: isDir } = backup?.result ?? {};
    const row = (label: Parameters<typeof t>[0], value: ReactNode) => (value ? [{ label: t(label), value }] : []);
    const { description, remediation } = resultText(backup?.result);
    return (
        <DataList
            items={[
                ...row("backups:fact.found", detail && detailText(detail)),
                ...row("backups:fact.message", message),
                ...row("problems:detail.meaning", description),
                ...row("problems:detail.remedy", remediation && <Commands text={remediation} />),
                ...row(check.unit ? "backups:fact.unit" : "backups:fact.path", <span className="font-mono wrap-anywhere">{target(check)}</span>),
                ...row("backups:fact.hosts", scope),
                ...row("backups:fact.maxAge", howLong(t, check.max_age_sec)),
                ...row("backups:fact.minSize", !!check.min_size && formatBytes(check.min_size)),
                ...row("backups:fact.size", check.age_only && t("backups:fact.ageOnly")),
                ...row("backups:fact.usualSize", !!usual && formatBytes(usual)),
                ...row("backups:fact.matched", !!matched && written(matched)),
                ...row("backups:fact.links", !!links && t("backups:fact.linksLeftOut", { count: links })),
                ...row(
                    "backups:fact.files",
                    files.length > 0 && (
                        <ul className="grid gap-1">
                            {files.map((f) => (
                                <li key={f.path} className="flex flex-wrap gap-x-3">
                                    <span className="font-mono text-xs wrap-anywhere">{f.path}</span>
                                    <span className="text-text-secondary">
                                        {!isDir && formatBytes(f.size)} {at(f.mtime_unix)}
                                    </span>
                                </li>
                            ))}
                        </ul>
                    ),
                ),
            ]}
        />
    );
}
