import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { CredentialFile } from "@/lib/api";

import { formatModeOctal } from "../../files/paths";
import { filterOptions, flagsColumn } from "../shared/flags";

// The kinds of internal/credentialfiles.
export const KIND_LABEL: Record<string, string> = {
    cloud: "Cloud",
    cluster: "Cluster",
    registry: "Package registry",
    git: "Git and login",
    database: "Database",
    gpg: "GPG key",
    mail: "Mail",
    tls_key: "TLS key",
    network: "VPN and network",
    env_file: ".env file",
};

// The flags of the collector, in the order of
// internal/credentialfiles/rules.go.
export const FLAG_LABEL: Record<string, string> = {
    readable_by_everyone: "Anyone can read",
    writable_by_everyone: "Anyone can write",
    owned_by_other: "Owned by another user",
    writable_by_group: "A group can write",
    readable_by_group: "A group can read",
    owner_has_no_account: "Owner has no account",
    protected_by_directory_only: "Only the directory is closed",
};

const secondary = "text-text-secondary";

export const ownerOf = (f: CredentialFile) => f.owner || (f.uid === undefined ? "Not reported" : `uid ${f.uid}`);

export function credentialFileColumns(users: readonly string[]): ServerColumn<CredentialFile>[] {
    return [
        {
            id: "path",
            header: "File",
            primary: true,
            cell: (f) => <span className="font-mono text-xs wrap-anywhere">{f.path}</span>,
        },
        {
            id: "kind",
            header: "Kind",
            phone: "left",
            className: secondary,
            filter: { options: filterOptions(KIND_LABEL) },
            cell: (f) => (
                <>
                    {KIND_LABEL[f.kind] ?? f.kind}
                    {!f.certain && <div className="text-xs text-text-muted">May hold none</div>}
                </>
            ),
        },
        {
            id: "user",
            header: "Home of",
            className: secondary,
            filter: { chip: "User", single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (f) => (f.user ? <span className="font-mono wrap-anywhere">{f.user}</span> : "System"),
        },
        {
            id: "owner",
            header: "Owner",
            className: secondary,
            cell: (f) => <span className="font-mono wrap-anywhere">{ownerOf(f)}</span>,
        },
        {
            id: "mode",
            header: "Mode",
            phone: "right",
            className: `font-mono ${secondary}`,
            cell: (f) => formatModeOctal(f.mode),
        },
        {
            id: "changed",
            header: "Changed",
            className: secondary,
            cell: (f) => <Ago at={new Date(f.mtime_unix * 1000)} />,
        },
        flagsColumn<CredentialFile>(FLAG_LABEL),
    ];
}
