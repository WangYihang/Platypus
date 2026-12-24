import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { HostCertificate, HostListener, NetworkSecurityItem } from "@/lib/api";

import { flagsColumn, labelled } from "../shared/flags";
import { locale, type T, t, type TextKey, word } from "@/i18n";

// The flags of internal/hostfacts/networksecurity/rules.go, by the table their items
// are in. Those of the firewall and of DNS are not in a table.
export const LISTENER_FLAGS: Record<string, TextKey> = {
    data_service_exposed: "system:netSecurity.flags.dataService",
    database_exposed: "system:netSecurity.flags.database",
    cleartext_service_exposed: "system:netSecurity.flags.cleartext",
};
export const CERTIFICATE_FLAGS: Record<string, TextKey> = {
    certificate_expired: "system:netSecurity.flags.expired",
    certificate_expires_soon: "system:netSecurity.flags.expiresSoon",
    weak_certificate: "system:netSecurity.flags.weak",
};

export const scopeLabel = (scope: HostListener["scope"]) => word("system:netSecurity.scopes", scope, t("system:shared.notKnown"));

const secondary = "text-text-secondary";
const muted = "text-xs font-normal text-text-muted";

type Row<K extends "listener" | "certificate"> = NetworkSecurityItem & { [P in K]: NonNullable<NetworkSecurityItem[P]> };
export type ListenerRow = Row<"listener">;
export type CertificateRow = Row<"certificate">;

export const listenerColumns = (t: T): ServerColumn<ListenerRow>[] => [
    {
        id: "port",
        header: t("system:columns.port"),
        primary: true,
        cell: ({ listener: l }) => (
            <>
                <span className="font-mono">{`${l.port}/${l.proto.replace("6", "")}`}</span>
                {l.service && <div className={muted}>{t("system:netSecurity.usually", { service: l.service })}</div>}
            </>
        ),
    },
    {
        id: "scope",
        header: t("system:netSecurity.reachedThrough"),
        phone: "left",
        className: secondary,
        cell: ({ listener: l }) => (
            <>
                {scopeLabel(l.scope)}
                <div className={`font-mono wrap-anywhere ${muted}`}>{l.address}</div>
            </>
        ),
    },
    {
        id: "programs",
        header: t("system:columns.program"),
        phone: "right",
        className: secondary,
        cell: ({ listener: l }) =>
            l.programs?.length ? (
                l.programs.map((p) => (
                    <div key={`${p.name} ${p.user} ${p.unit}`} className="font-mono wrap-anywhere">
                        {p.name}
                        <div className={muted}>{[p.user, p.unit].filter(Boolean).join(" · ")}</div>
                    </div>
                ))
            ) : (
                <span className="text-text-muted">{t("system:shared.notKnown")}</span>
            ),
    },
    flagsColumn<ListenerRow>(labelled(LISTENER_FLAGS)),
];

export const certificateColumns = (t: T): ServerColumn<CertificateRow>[] => [
    {
        id: "names",
        header: t("system:netSecurity.certificate"),
        primary: true,
        cell: ({ certificate: c }) => (
            <div className="wrap-anywhere">
                <span>{certificateName(c)}</span>
                <div className={`font-mono ${muted}`}>{c.path}</div>
            </div>
        ),
    },
    {
        id: "issuer",
        header: t("system:netSecurity.issuedBy"),
        className: secondary,
        cell: ({ certificate: c }) => <span className="wrap-anywhere">{c.self_signed ? t("system:netSecurity.itself") : commonName(c.issuer) || t("system:shared.notKnown")}</span>,
    },
    {
        id: "expires",
        header: t("system:netSecurity.expires"),
        phone: "left",
        className: secondary,
        cell: ({ certificate: { not_after_unix: end } }) =>
            end ? <span title={new Date(end * 1000).toLocaleString(locale())}><Ago at={new Date(end * 1000)} /></span> : t("system:shared.notKnown"),
    },
    { id: "key", header: t("system:columns.key"), phone: "right", className: secondary, cell: ({ certificate: c }) => c.key ?? t("system:shared.notKnown") },
    // A filter of its own: ?flags= is the listeners'.
    { ...flagsColumn<CertificateRow>(labelled(CERTIFICATE_FLAGS)), id: "cert_flags" },
];

/** What a certificate is for, in a few words. */
function certificateName(c: HostCertificate) {
    if (c.error) return t("system:shared.unreadable");
    const [first, second] = c.names;
    if (!first) return commonName(c.subject) || t("system:shared.noName");
    if (!second) return first;
    return t("system:shared.andMore", { items: first, n: c.names_total - 1 });
}

// commonName is the CN of a name such as "CN=R11,O=Let's Encrypt,C=US", or
// all of it.
const commonName = (name = "") => /(?:^|,)CN=((?:\\.|[^,\\])+)/.exec(name)?.[1]?.replaceAll("\\", "") ?? name;
