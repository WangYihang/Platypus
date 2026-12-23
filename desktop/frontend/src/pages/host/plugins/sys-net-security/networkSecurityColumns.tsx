import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { HostCertificate, HostListener, NetworkSecurityItem } from "@/lib/api";

import { flagsColumn } from "../shared/flags";

// The flags of internal/networksecurity/rules.go, by the table their items
// are in. Those of the firewall and of DNS are not in a table.
export const LISTENER_FLAGS: Record<string, string> = {
    data_service_exposed: "Often has no login",
    database_exposed: "Database can be reached",
    cleartext_service_exposed: "Sends passwords unencrypted",
};
export const CERTIFICATE_FLAGS: Record<string, string> = {
    certificate_expired: "Expired",
    certificate_expires_soon: "Expires soon",
    weak_certificate: "Weak cryptography",
};

const SCOPE_LABEL: Record<HostListener["scope"], string> = {
    all: "Every address of the host",
    public: "A public address",
    private: "A private network",
    link_local: "The local link",
    loopback: "Only this host",
};
export const scopeLabel = (scope: HostListener["scope"]) => SCOPE_LABEL[scope] ?? "Not known";

const secondary = "text-text-secondary";
const muted = "text-xs font-normal text-text-muted";

type Row<K extends "listener" | "certificate"> = NetworkSecurityItem & { [P in K]: NonNullable<NetworkSecurityItem[P]> };
export type ListenerRow = Row<"listener">;
export type CertificateRow = Row<"certificate">;

export const LISTENER_COLUMNS: ServerColumn<ListenerRow>[] = [
    {
        id: "port",
        header: "Port",
        primary: true,
        cell: ({ listener: l }) => (
            <>
                <span className="font-mono">{`${l.port}/${l.proto.replace("6", "")}`}</span>
                {l.service && <div className={muted}>Usually {l.service}</div>}
            </>
        ),
    },
    {
        id: "scope",
        header: "Reached through",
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
        header: "Program",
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
                <span className="text-text-muted">Not known</span>
            ),
    },
    flagsColumn<ListenerRow>(LISTENER_FLAGS),
];

export const CERTIFICATE_COLUMNS: ServerColumn<CertificateRow>[] = [
    {
        id: "names",
        header: "Certificate",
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
        header: "Issued by",
        className: secondary,
        cell: ({ certificate: c }) => <span className="wrap-anywhere">{c.self_signed ? "Itself" : commonName(c.issuer) || "Not known"}</span>,
    },
    {
        id: "expires",
        header: "Expires",
        phone: "left",
        className: secondary,
        cell: ({ certificate: { not_after_unix: end } }) =>
            end ? <span title={new Date(end * 1000).toLocaleString()}><Ago at={new Date(end * 1000)} /></span> : "Not known",
    },
    { id: "key", header: "Key", phone: "right", className: secondary, cell: ({ certificate: c }) => c.key ?? "Not known" },
    // A filter of its own: ?flags= is the listeners'.
    { ...flagsColumn<CertificateRow>(CERTIFICATE_FLAGS), id: "cert_flags" },
];

/** What a certificate is for, in a few words. */
function certificateName(c: HostCertificate) {
    if (c.error) return "Could not be read";
    const [first, second] = c.names;
    if (!first) return commonName(c.subject) || "No name";
    if (!second) return first;
    return `${first} and ${c.names_total - 1} more`;
}

// commonName is the CN of a name such as "CN=R11,O=Let's Encrypt,C=US", or
// all of it.
const commonName = (name = "") => /(?:^|,)CN=((?:\\.|[^,\\])+)/.exec(name)?.[1].replaceAll("\\", "") ?? name;
