import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { PackageAuditItem, PackageRepository, PackageUpdate } from "@/lib/api";

import FileLink from "../shared/FileLink";
import { flagsColumn } from "../shared/flags";

// The flags of internal/packageaudit/rules.go, by the table their items are
// in. Those of old lists, a restart and files are not in a table.
export const UPDATE_FLAGS: Record<string, string> = { security_updates_pending: "Security update" };
export const REPOSITORY_FLAGS: Record<string, string> = {
    repository_not_signed: "Not signed",
    repository_over_http: "Plain HTTP",
};

const secondary = "text-text-secondary";
const muted = "text-xs font-normal text-text-muted";

type Row<K extends "update" | "repository" | "key" | "changed_file"> = PackageAuditItem & { [P in K]: NonNullable<PackageAuditItem[P]> };
export type UpdateRow = Row<"update">;
export type RepositoryRow = Row<"repository">;
export type KeyRow = Row<"key">;
export type FileRow = Row<"changed_file">;

const SECURITY: Record<PackageUpdate["security"], string> = { yes: "Yes", no: "No", not_marked: "Not known" };
export const securityLabel = (u: PackageUpdate) => SECURITY[u.security] ?? "Not known";

const SIGNED: Record<PackageRepository["signed"], string> = {
    yes: "Must be signed",
    no: "Not checked",
    not_known: "Not known",
};
export const signedLabel = (r: PackageRepository) => SIGNED[r.signed] ?? "Not known";

export const UPDATE_COLUMNS: ServerColumn<UpdateRow>[] = [
    {
        id: "name",
        header: "Package",
        primary: true,
        cell: ({ update: u }) => <span className="font-mono wrap-anywhere">{u.name}</span>,
    },
    {
        id: "versions",
        header: "Installed and available",
        phone: "left",
        className: secondary,
        cell: ({ update: u }) => (
            <span className="font-mono text-xs wrap-anywhere">
                {u.installed || "?"} → {u.available}
            </span>
        ),
    },
    {
        id: "repository",
        header: "Repository",
        className: secondary,
        cell: ({ update: u }) => <span className="wrap-anywhere">{u.repository || "Not known"}</span>,
    },
    {
        id: "security",
        header: "Fixes a security flaw",
        phone: "right",
        className: secondary,
        cell: ({ update: u }) => (
            <>
                {securityLabel(u)}
                {(u.severity || u.advisory) && (
                    <div className={`wrap-anywhere ${muted}`}>{[u.severity, u.advisory].filter(Boolean).join(" · ")}</div>
                )}
            </>
        ),
    },
    flagsColumn<UpdateRow>(UPDATE_FLAGS),
];

export const REPOSITORY_COLUMNS: ServerColumn<RepositoryRow>[] = [
    {
        id: "name",
        header: "Repository",
        primary: true,
        cell: ({ repository: r }) => (
            <div className="wrap-anywhere">
                {r.name}
                <div className={`font-mono ${muted}`}>{r.urls?.[0] ?? "No address"}</div>
            </div>
        ),
    },
    {
        id: "enabled",
        header: "In use",
        phone: "left",
        className: secondary,
        cell: ({ repository: r }) => (r.enabled ? "In use" : "Turned off"),
    },
    { id: "signed", header: "Signature", phone: "right", className: secondary, cell: ({ repository: r }) => signedLabel(r) },
    // A filter of its own: ?flags= is the updates'.
    { ...flagsColumn<RepositoryRow>(REPOSITORY_FLAGS), id: "repo_flags" },
];

export const FILE_COLUMNS: ServerColumn<FileRow>[] = [
    { id: "name", header: "File", primary: true, cell: ({ changed_file: f }) => <FileLink path={f.path} /> },
];

export const KEY_COLUMNS: ServerColumn<KeyRow>[] = [
    {
        id: "name",
        header: "Key",
        primary: true,
        cell: ({ key: k }) => (
            <div className="wrap-anywhere">
                {k.name || "No name"}
                <div className={`font-mono ${muted}`}>{k.path ?? "RPM database"}</div>
            </div>
        ),
    },
    {
        id: "fingerprint",
        header: "Fingerprint",
        phone: "below",
        className: `${secondary} whitespace-normal`,
        cell: ({ key: k }) =>
            k.fingerprint ? (
                <span className="font-mono text-xs break-all">{k.fingerprint}</span>
            ) : (
                `Could not be read: ${k.error ?? "not known"}`
            ),
    },
    {
        id: "scope",
        header: "Trusted for",
        phone: "left",
        className: secondary,
        cell: ({ key: k }) =>
            k.all_repositories ? <Badge>Every repository</Badge> : "Repositories that name it",
    },
];
