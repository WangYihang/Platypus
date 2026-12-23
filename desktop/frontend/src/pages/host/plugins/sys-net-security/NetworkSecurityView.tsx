import { useQuery } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import {
    type HostAudit,
    type HostFirewall,
    type InventoryFinding,
    type NetworkSecurityItem,
    networkSecurity,
} from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import { formatModeOctal } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import ItemSection, { showIn } from "../shared/ItemSection";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged } from "../shared/flags";
import {
    CERTIFICATE_COLUMNS,
    CERTIFICATE_FLAGS,
    type CertificateRow,
    LISTENER_COLUMNS,
    LISTENER_FLAGS,
    type ListenerRow,
    scopeLabel,
} from "./networkSecurityColumns";
import { type TextKey, useT } from "@/i18n";

const FILTERS = ["flags"] as const;
const CERT_FILTERS = ["cert_flags"] as const;
type HostProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// NetworkSecurityView is the stored inventory of what can be reached on the
// host, what filters it, who answers its DNS questions, and its TLS
// certificates (#477).
export default function NetworkSecurityView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const key = qk.hostNetworkSecurity(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => networkSecurity.get(projectID, hostID), enabled: active });
    const listeners = useTableState(FILTERS);
    // A search of its own: ?q= is the listeners'.
    const certificates = useTableState(CERT_FILTERS, undefined, "cert");
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what="the network security" error={query.error} onRetry={query.refetch} />;
    }
    const host = { projectID, hostID, active };
    const items = { ...host, audit, api: networkSecurity, queryKey: key };
    const more = (finding: InventoryFinding) => (
        <>
            <ShowFlagged finding={finding} labels={LISTENER_FLAGS} noun="listener" show={(flag) => showIn("listeners", () => listeners.setFilter("flags", [flag]))} />
            <ShowFlagged
                finding={finding}
                labels={CERTIFICATE_FLAGS}
                noun="certificate"
                show={(flag) => showIn("certificates", () => certificates.setFilter("cert_flags", [flag]))}
            />
        </>
    );
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                {...host}
                kind="network_security"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => networkSecurity.refresh(projectID, hostID)}
                collected={(res) => `${res.items} items`}
            />
            {audit.collected ? (
                <>
                    <AuditFindings audit={audit} more={more} />
                    <FirewallAndDNS {...host} />
                    <ItemSection<ListenerRow>
                        {...items}
                        type="listener"
                        id="listeners"
                        title="Listeners"
                        aside={t("system:shared.asOfLast")}
                        none={t("system:netSecurity.listeners.none")}
                        state={listeners}
                        noun="listener"
                        flags={listeners.filters.flags}
                        columns={LISTENER_COLUMNS}
                        rowID={({ listener: l }) => `${l.proto} ${l.address} ${l.port}`}
                        search="Search port, address or program"
                    />
                    <ItemSection<CertificateRow>
                        {...items}
                        type="certificate"
                        id="certificates"
                        title="Certificates"
                        aside={t("system:netSecurity.certificates.aside")}
                        none={t("system:netSecurity.certificates.none")}
                        state={certificates}
                        noun="certificate"
                        flags={certificates.filters.cert_flags}
                        columns={CERTIFICATE_COLUMNS}
                        rowID={({ certificate: c }) => c.path}
                        search="Search name or path"
                        detail={(row) => <CertificateDetails row={row} />}
                    />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<ShieldCheck />}
                    title="The network security was not collected yet"
                    description="It is read when the agent connects, on a schedule, and with “Collect now”. The host looks nothing up and connects to nothing."
                />
            )}
        </div>
    );
}

const STATE: Record<HostFirewall["state"], { label: string; tone: Tone }> = {
    default_deny: { label: "Blocks what no rule allows", tone: "success" },
    partial: { label: "Blocks only some", tone: "warning" },
    open: { label: "Lets everything in", tone: "warning" },
    no_tool: { label: "No firewall", tone: "warning" },
    unknown: { label: "Not known", tone: "neutral" },
};

const SMALL = { type: ["firewall", "resolver", "resolver_file", "setting"], limit: 200 };

function FirewallAndDNS({ projectID, hostID, active }: HostProps) {
    const { data, error, refetch } = useQuery({
        queryKey: [...qk.hostNetworkSecurity(projectID, hostID), "small"],
        queryFn: () => networkSecurity.list(projectID, hostID, SMALL),
        enabled: active,
    });
    if (!data) return <StateView state="loading" what="the firewall and DNS" error={error} onRetry={refetch} />;
    const firewall = data.items.flatMap((i) => i.firewall ?? []);
    return (
        <>
            <Section title="Firewall" aside="What happens to connections that come in">
                {firewall.length === 0 ? (
                    <p className="text-text-secondary">Not known.</p>
                ) : (
                    <DataList items={firewall.map(firewallRow)} />
                )}
            </Section>
            <Section title="DNS" aside="As configured; nobody was asked">
                <DNS items={data.items} />
            </Section>
        </>
    );
}

function firewallRow(f: HostFirewall) {
    const { label, tone } = STATE[f.state] ?? { label: f.state, tone: "neutral" };
    return {
        label: f.family === "ipv6" ? "IPv6" : "IPv4",
        value: (
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <Badge dot tone={tone}>
                    {label}
                </Badge>
                <span className="min-w-0 text-xs wrap-anywhere text-text-secondary">
                    {f.reason || `${f.backend}, ${f.rules} ${f.rules === 1 ? "rule" : "rules"}`}
                </span>
            </div>
        ),
    };
}

const SETTING_LABEL: Record<string, string> = {
    search: "Search domains",
    domain: "Domain",
    options: "Options",
    ipv6: "IPv6",
};

const note = "text-xs text-text-secondary";

function DNS({ items }: { items: readonly NetworkSecurityItem[] }) {
    const servers = items.flatMap((i) => i.resolver ?? []);
    const settings = items.flatMap((i) => i.setting ?? []).filter((s) => s.name !== "ipv6");
    const files = items.flatMap((i) => i.resolver_file ?? []);
    if (servers.length + settings.length + files.length === 0) {
        return <p className="text-text-secondary">No resolver is configured in the usual files.</p>;
    }
    return (
        <DataList
            items={[
                {
                    label: "Servers",
                    value: servers.length
                        ? servers.map((r) => (
                              <div key={`${r.path}:${r.line}`} className="flex flex-wrap items-baseline gap-x-3">
                                  <span className="font-mono wrap-anywhere">{r.address}</span>
                                  <span className={note}>{r.operator ?? (r.scope ? scopeLabel(r.scope) : "A name")}</span>
                              </div>
                          ))
                        : "None",
                },
                ...settings.map((s) => ({
                    label: SETTING_LABEL[s.name] ?? s.name,
                    value: <span className="font-mono wrap-anywhere">{s.value || "Empty"}</span>,
                })),
                {
                    label: "Files",
                    value: files.map((f) => (
                        <div key={f.path} className="flex flex-wrap items-baseline gap-x-3">
                            <FileLink path={f.path} />
                            <span className={note}>
                                mode {formatModeOctal(f.mode)}
                                {f.target && `, links to ${f.target}`}
                            </span>
                        </div>
                    )),
                },
            ]}
        />
    );
}

function CertificateDetails({ row: { certificate: c } }: { row: CertificateRow }) {
    const file = { label: "File", value: <FileLink path={c.path} /> };
    if (c.error) return <DataList items={[file, { label: "Error", value: c.error }]} />;
    const time = (unix = 0) => new Date(unix * 1000).toLocaleString();
    const left = c.names_total - c.names.length;
    return (
        <DataList
            items={[
                file,
                { label: "Names", value: `${c.names.join(", ") || "None"}${left > 0 ? ` and ${left} more` : ""}` },
                { label: "Subject", value: c.subject || "Empty" },
                { label: "Issuer", value: c.issuer || "Empty" },
                { label: "Valid", value: `${time(c.not_before_unix)} to ${time(c.not_after_unix)}` },
                { label: "Signature", value: c.signature },
                { label: "Authority", value: c.ca ? "Yes, it may issue certificates" : "No" },
                { label: "After it in the file", value: `${c.more} more ${c.more === 1 ? "certificate" : "certificates"}` },
            ]}
        />
    );
}

const COUNTS: Record<string, TextKey> = {
    trusted_authorities: "system:netSecurity.notListed.authorities",
    binary_certificates: "system:netSecurity.notListed.binary",
};

function Coverage({ audit }: { audit: HostAudit }) {
    const to = (view: string, label: string) => (
        <Link to={`../${view}`} relative="path" className={linkClass}>
            {label}
        </Link>
    );
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="thing"
        >
            Nothing was scanned, looked up or connected to. Not seen: a firewall outside the host, sockets and rules of
            containers with a network of their own, rules of iptables-legacy next to nftables, and certificates in other
            places than /etc/ssl, /etc/pki, /etc/letsencrypt, /etc/kubernetes and those of nginx, Apache and HAProxy. A port
            number does not prove what answers there. See {to("network", "Network")} and {to("firewall", "Firewall")} for
            what they are right now.
        </AuditCoverage>
    );
}
