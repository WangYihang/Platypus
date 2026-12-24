import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { PackageAuditItem, PackageRepository, PackageUpdate } from "@/lib/api";

import FileLink from "../shared/FileLink";
import { flagsColumn, labelled } from "../shared/flags";
import { type T, t, type TextKey, word } from "@/i18n";

// The flags of internal/hostfacts/packageaudit/rules.go, by the table their items are
// in. Those of old lists, a restart and files are not in a table.
export const UPDATE_FLAGS: Record<string, TextKey> = { security_updates_pending: "system:packageAudit.flags.security" };
export const REPOSITORY_FLAGS: Record<string, TextKey> = {
    repository_not_signed: "system:packageAudit.flags.notSigned",
    repository_over_http: "system:packageAudit.flags.http",
};

const secondary = "text-text-secondary";
const muted = "text-xs font-normal text-text-muted";

type Row<K extends "update" | "repository" | "key" | "changed_file"> = PackageAuditItem & { [P in K]: NonNullable<PackageAuditItem[P]> };
export type UpdateRow = Row<"update">;
export type RepositoryRow = Row<"repository">;
export type KeyRow = Row<"key">;
export type FileRow = Row<"changed_file">;

const securityLabel = (u: PackageUpdate) => word("system:shared.yesNo", u.security, t("system:shared.notKnown"));
export const signedLabel = (r: PackageRepository) => word("system:packageAudit.signed", r.signed, t("system:shared.notKnown"));

const sourceColumn = (t: T): ServerColumn<UpdateRow> => ({
    id: "repository",
    header: t("system:packageAudit.repository"),
    className: secondary,
    cell: ({ update: u }) => <span className="wrap-anywhere">{u.repository || t("system:shared.notKnown")}</span>,
});

const securityColumn = (t: T): ServerColumn<UpdateRow> => ({
    id: "security",
    header: t("system:packageAudit.fixesFlaw"),
    phone: "below",
    className: secondary,
    cell: ({ update: u }) => (
        <>
            <span className="md:hidden">{t("system:packageAudit.fixesFlaw")}{t("common:colon")}</span>
            {securityLabel(u)}
            {(u.severity || u.advisory) && (
                <div className={`wrap-anywhere ${muted}`}>{[u.severity, u.advisory].filter(Boolean).join(" · ")}</div>
            )}
        </>
    ),
});

/** Updates of Windows have a title, and neither a name nor versions. */
export const windowsUpdateColumns = (t: T): ServerColumn<UpdateRow>[] => [
    {
        id: "name",
        header: t("system:packageAudit.windows.update"),
        primary: true,
        cell: ({ update: u }) => <span className="wrap-anywhere">{u.name}</span>,
    },
    { ...sourceColumn(t), header: t("system:packageAudit.windows.source") },
    securityColumn(t),
    flagsColumn<UpdateRow>(labelled(UPDATE_FLAGS)),
];

export const updateColumns = (t: T): ServerColumn<UpdateRow>[] => [
    {
        id: "name",
        header: t("system:columns.package"),
        primary: true,
        cell: ({ update: u }) => <span className="font-mono wrap-anywhere">{u.name}</span>,
    },
    {
        id: "versions",
        header: t("system:packageAudit.versions"),
        phone: "left",
        className: secondary,
        cell: ({ update: u }) => (
            <span className="font-mono text-xs wrap-anywhere">
                {u.installed || "?"} → {u.available}
            </span>
        ),
    },
    sourceColumn(t),
    securityColumn(t),
    flagsColumn<UpdateRow>(labelled(UPDATE_FLAGS)),
];

export const repositoryColumns = (t: T): ServerColumn<RepositoryRow>[] => [
    {
        id: "name",
        header: t("system:packageAudit.repository"),
        primary: true,
        cell: ({ repository: r }) => (
            <div className="wrap-anywhere">
                {r.name}
                <div className={`font-mono ${muted}`}>{r.urls?.[0] ?? t("system:packageAudit.noAddress")}</div>
            </div>
        ),
    },
    {
        id: "enabled",
        header: t("system:packageAudit.inUse"),
        phone: "left",
        className: secondary,
        cell: ({ repository: r }) => t(r.enabled ? "system:packageAudit.inUse" : "system:packageAudit.turnedOff"),
    },
    { id: "signed", header: t("system:columns.signature"), phone: "right", className: secondary, cell: ({ repository: r }) => signedLabel(r) },
    // A filter of its own: ?flags= is the updates'.
    { ...flagsColumn<RepositoryRow>(labelled(REPOSITORY_FLAGS)), id: "repo_flags" },
];

export const fileColumns = (t: T): ServerColumn<FileRow>[] => [
    { id: "name", header: t("system:columns.file"), primary: true, cell: ({ changed_file: f }) => <FileLink path={f.path} /> },
];

export const keyColumns = (t: T): ServerColumn<KeyRow>[] => [
    {
        id: "name",
        header: t("system:columns.key"),
        primary: true,
        cell: ({ key: k }) => (
            <div className="wrap-anywhere">
                {k.name || t("system:shared.noName")}
                <div className={`font-mono ${muted}`}>{k.path ?? t("system:packageAudit.rpmDatabase")}</div>
            </div>
        ),
    },
    {
        id: "fingerprint",
        header: t("system:packageAudit.fingerprint"),
        phone: "below",
        className: `${secondary} whitespace-normal`,
        cell: ({ key: k }) =>
            k.fingerprint ? (
                <span className="font-mono text-xs break-all">{k.fingerprint}</span>
            ) : (
                t("system:packageAudit.keyUnreadable", { error: k.error ?? t("system:packageAudit.errorNotKnown") })
            ),
    },
    {
        id: "scope",
        header: t("system:packageAudit.trustedFor"),
        phone: "left",
        className: secondary,
        cell: ({ key: k }) =>
            k.all_repositories ? <Badge>{t("system:packageAudit.everyRepository")}</Badge> : t("system:packageAudit.namingRepositories"),
    },
];
