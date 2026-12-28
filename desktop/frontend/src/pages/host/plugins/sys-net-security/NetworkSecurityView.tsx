import { useMemo } from "react";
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
import { reasonText } from "@/lib/detailText";
import { counted } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import { formatModeOctal } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import ItemSection, { showIn } from "../shared/ItemSection";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged, labelled } from "../shared/flags";
import {
    CERTIFICATE_FLAGS,
    type CertificateRow,
    LISTENER_FLAGS,
    type ListenerRow,
    certificateColumns,
    listenerColumns,
    scopeLabel,
} from "./networkSecurityColumns";
import { locale, t, type TextKey, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";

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
    const columns = useMemo(() => ({ listeners: listenerColumns(t), certificates: certificateColumns(t) }), [t]);
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what={t("system:netSecurity.these")} error={query.error} onRetry={query.refetch} />;
    }
    const host = { projectID, hostID, active };
    const items = { ...host, audit, api: networkSecurity, queryKey: key };
    const more = (finding: InventoryFinding) => (
        <>
            <ShowFlagged finding={finding} labels={labelled(LISTENER_FLAGS)} noun="listener" show={(flag) => showIn("listeners", () => listeners.setFilter("flags", [flag]))} />
            <ShowFlagged
                finding={finding}
                labels={labelled(CERTIFICATE_FLAGS)}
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
                collected={(res) => t("system:shared.items", { count: res.items })}
            />
            {audit.collected ? (
                <>
                    <AuditFindings audit={audit} more={more} />
                    <FirewallAndDNS {...host} />
                    <ItemSection<ListenerRow>
                        {...items}
                        type="listener"
                        id="listeners"
                        title={t("system:netSecurity.listeners.title")}
                        aside={t("system:shared.asOfLast")}
                        none={t("system:netSecurity.listeners.none")}
                        state={listeners}
                        noun="listener"
                        flags={listeners.filters.flags}
                        columns={columns.listeners}
                        rowID={({ listener: l }) => `${l.proto} ${l.address} ${l.port}`}
                        search={t("system:netSecurity.listeners.search")}
                    />
                    <ItemSection<CertificateRow>
                        {...items}
                        type="certificate"
                        id="certificates"
                        title={t("system:netSecurity.certificates.title")}
                        aside={t("system:netSecurity.certificates.aside")}
                        none={t("system:netSecurity.certificates.none")}
                        state={certificates}
                        noun="certificate"
                        flags={certificates.filters.cert_flags}
                        columns={columns.certificates}
                        rowID={({ certificate: c }) => c.path}
                        search={t("system:netSecurity.certificates.search")}
                        detail={(row) => <CertificateDetails row={row} />}
                    />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<ShieldCheck />}
                    title={t("system:netSecurity.notCollected")}
                    description={t("system:netSecurity.hint")}
                />
            )}
        </div>
    );
}

const STATE_TONE: Record<HostFirewall["state"], Tone> = {
    default_deny: "success",
    partial: "warning",
    open: "warning",
    no_tool: "warning",
    unknown: "neutral",
};

const SMALL = { type: ["firewall", "resolver", "resolver_file", "setting"], limit: 200 };

function FirewallAndDNS({ projectID, hostID, active }: HostProps) {
    const t = useT();
    const { data, error, refetch } = useQuery({
        queryKey: [...qk.hostNetworkSecurity(projectID, hostID), "small"],
        queryFn: () => networkSecurity.list(projectID, hostID, SMALL),
        enabled: active,
    });
    if (!data) return <StateView state="loading" what={t("system:netSecurity.firewallAndDNS")} error={error} onRetry={refetch} />;
    const firewall = data.items.flatMap((i) => i.firewall ?? []);
    return (
        <>
            <Section title={t("system:netSecurity.firewall.title")} aside={t("system:netSecurity.firewall.aside")}>
                {firewall.length === 0 ? (
                    <p className="text-text-secondary">{t("system:netSecurity.firewall.notKnown")}</p>
                ) : (
                    <DataList items={firewall.map(firewallRow)} />
                )}
            </Section>
            <Section title="DNS" aside={t("system:netSecurity.dns.aside")}>
                <DNS items={data.items} />
            </Section>
        </>
    );
}

function firewallRow(f: HostFirewall) {

    return {
        // i18n-ignore: names of protocols
        label: f.family === "ipv6" ? "IPv6" : "IPv4",
        value: (
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <Badge dot tone={STATE_TONE[f.state] ?? "neutral"}>
                    {word("system:netSecurity.firewall.states", f.state)}
                </Badge>
                <span className="min-w-0 text-xs wrap-anywhere text-text-secondary">
                    {(f.reason && reasonText(f.reason)) ||
                        t("system:netSecurity.firewall.rules", { backend: f.backend ?? "", rules: counted(t, "rule", f.rules, f.rules) })}
                </span>
            </div>
        ),
    };
}

const note = "text-xs text-text-secondary";

function DNS({ items }: { items: readonly NetworkSecurityItem[] }) {
    const t = useT();
    const servers = items.flatMap((i) => i.resolver ?? []);
    const settings = items.flatMap((i) => i.setting ?? []).filter((s) => s.name !== "ipv6");
    const files = items.flatMap((i) => i.resolver_file ?? []);
    if (servers.length + settings.length + files.length === 0) {
        return <p className="text-text-secondary">{t("system:netSecurity.dns.none")}</p>;
    }
    return (
        <DataList
            items={[
                {
                    label: t("system:netSecurity.dns.servers"),
                    value: servers.length
                        ? servers.map((r) => (
                              <div key={`${r.path}:${r.line}`} className="flex flex-wrap items-baseline gap-x-3">
                                  <span className="font-mono wrap-anywhere">{r.address}</span>
                                  <span className={note}>{r.operator ?? (r.scope ? scopeLabel(r.scope) : t("system:netSecurity.dns.aName"))}</span>
                              </div>
                          ))
                        : t("system:shared.none"),
                },
                ...settings.map((s) => ({
                    label: word("system:netSecurity.dns.settings", s.name),
                    value: <span className="font-mono wrap-anywhere">{s.value || t("system:shared.empty")}</span>,
                })),
                {
                    label: t("system:netSecurity.dns.files"),
                    value: files.map((f) => (
                        <div key={f.path} className="flex flex-wrap items-baseline gap-x-3">
                            <FileLink path={f.path} />
                            <span className={note}>
                                {t(f.target ? "system:netSecurity.dns.modeAndTarget" : "system:netSecurity.dns.mode", {
                                    mode: formatModeOctal(f.mode),
                                    target: f.target ?? "",
                                })}
                            </span>
                        </div>
                    )),
                },
            ]}
        />
    );
}

function CertificateDetails({ row: { certificate: c } }: { row: CertificateRow }) {
    const t = useT();
    const file = { label: t("system:columns.file"), value: <FileLink path={c.path} /> };
    if (c.error) return <DataList items={[file, { label: t("system:netSecurity.details.error"), value: c.error }]} />;
    const time = (unix = 0) => new Date(unix * 1000).toLocaleString(locale());
    const left = c.names_total - c.names.length;
    const names = c.names.join(", ") || t("system:shared.none");
    return (
        <DataList
            items={[
                file,
                { label: t("system:netSecurity.details.names"), value: left > 0 ? t("system:shared.andMore", { items: names, n: left }) : names },
                { label: t("system:netSecurity.details.subject"), value: c.subject || t("system:shared.empty") },
                { label: t("system:netSecurity.details.issuer"), value: c.issuer || t("system:shared.empty") },
                {
                    label: t("system:netSecurity.details.valid"),
                    value: t("system:netSecurity.details.fromTo", { from: time(c.not_before_unix), to: time(c.not_after_unix) }),
                },
                { label: t("system:columns.signature"), value: c.signature },
                { label: t("system:netSecurity.details.authority"), value: t(c.ca ? "system:netSecurity.details.isCA" : "system:shared.yesNo.no") },
                { label: t("system:netSecurity.details.afterIt"), value: t("system:netSecurity.details.more", { count: c.more }) },
            ]}
        />
    );
}

const COUNTS: Record<string, TextKey> = {
    trusted_authorities: "system:netSecurity.notListed.authorities",
    binary_certificates: "system:netSecurity.notListed.binary",
};

function Coverage({ audit }: { audit: HostAudit }) {
    const to = (view: string) => <Link to={`../${view}`} relative="path" className={linkClass} />;
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="thing"
        >
            <Trans k="system:netSecurity.coverage" parts={{ network: to("network"), firewall: to("firewall") }} />
        </AuditCoverage>
    );
}
