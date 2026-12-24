import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { CredentialFile } from "@/lib/api";

import { formatModeOctal } from "../../files/paths";
import { flagsColumn } from "../shared/flags";
import { type T, t, type TextKey, word } from "@/i18n";

// The kinds of internal/hostfacts/credentialfiles.
const KINDS = ["cloud", "cluster", "registry", "git", "database", "gpg", "mail", "tls_key", "network", "env_file"] as const;

// The flags of the collector, in the order of
// internal/hostfacts/credentialfiles/rules.go.
const FLAGS: Record<string, TextKey> = {
    readable_by_everyone: "collected:credentials.flags.readable_by_everyone",
    writable_by_everyone: "collected:credentials.flags.writable_by_everyone",
    owned_by_other: "collected:credentials.flags.of_another_user",
    writable_by_group: "collected:credentials.flags.writable_by_group",
    readable_by_group: "collected:credentials.flags.readable_by_group",
    owner_has_no_account: "collected:credentials.flags.owner_has_no_account",
    protected_by_directory_only: "collected:credentials.flags.protected_by_directory_only",
};
export const flagLabels = (t: T): Record<string, string> =>
    Object.fromEntries(Object.entries(FLAGS).map(([flag, text]) => [flag, t(text)]));

const secondary = "text-text-secondary";

export const ownerOf = (f: CredentialFile) => f.owner || (f.uid === undefined ? t("collected:facts.notReported") : `uid ${f.uid}`);

export function credentialFileColumns(t: T, users: readonly string[]): ServerColumn<CredentialFile>[] {
    return [
        {
            id: "path",
            header: t("collected:facts.file"),
            primary: true,
            cell: (f) => <span className="font-mono text-xs wrap-anywhere">{f.path}</span>,
        },
        {
            id: "kind",
            header: t("collected:facts.kind"),
            phone: "left",
            className: secondary,
            filter: { options: KINDS.map((value) => ({ value, label: t(`collected:credentials.kinds.${value}`) })) },
            cell: (f) => (
                <>
                    {word("collected:credentials.kinds", f.kind)}
                    {!f.certain && <div className="text-xs text-text-muted">{t("collected:credentials.uncertain")}</div>}
                </>
            ),
        },
        {
            id: "user",
            header: t("collected:facts.homeOf"),
            className: secondary,
            filter: { chip: t("collected:facts.user"), single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (f) => (f.user ? <span className="font-mono wrap-anywhere">{f.user}</span> : t("collected:facts.system")),
        },
        {
            id: "owner",
            header: t("collected:facts.owner"),
            className: secondary,
            cell: (f) => <span className="font-mono wrap-anywhere">{ownerOf(f)}</span>,
        },
        {
            id: "mode",
            header: t("collected:facts.mode"),
            phone: "right",
            className: `font-mono ${secondary}`,
            cell: (f) => formatModeOctal(f.mode),
        },
        {
            id: "changed",
            header: t("collected:facts.changed"),
            className: secondary,
            cell: (f) => <Ago at={new Date(f.mtime_unix * 1000)} />,
        },
        flagsColumn<CredentialFile>(flagLabels(t)),
    ];
}
