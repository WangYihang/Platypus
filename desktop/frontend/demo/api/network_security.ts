import type * as api from "@/lib/api/schema.gen";

import { rulesOf } from "../world/firewall";
import type { Host } from "../world/host";
import { DAY, OPENED, iso } from "../world/time";
import { type Audit, auditRoutes } from "./audits";
import { listeners } from "./listeners";

type Item = api.NetworksecurityItem;

const NAMES: Record<number, string> = { 22: "SSH", 25: "SMTP", 80: "HTTP", 443: "HTTPS", 445: "SMB", 631: "IPP", 993: "IMAPS", 2049: "NFS", 4222: "NATS", 5432: "PostgreSQL", 6379: "Redis", 9090: "Prometheus" };
const EXPOSED: Record<number, api.AuditFlag> = { 6379: { flag: "data_service_exposed", severity: "high" }, 5432: { flag: "database_exposed", severity: "low" } };

/** Where a certificate is, its first name and the days that are left. That of edge-01 was not renewed. */
const CERTIFICATES: Record<string, [path: string, name: string, left: number]> = {
    web: ["/etc/nginx/ssl/shop.pem", "shop.example.com", 61], edge: ["/etc/haproxy/certs/shop.pem", "shop.example.com", 12], mail: ["/etc/pki/tls/certs/mail.pem", "mail.example.com", 43],
};

function certificates({ facts: { role } }: Host): Item[] {
    const [path, name, left] = CERTIFICATES[role] ?? [];
    if (!path || !name || !left) return [];
    const ends = Math.floor(OPENED / DAY) * DAY + left * DAY + 41_327;
    const certificate = { path, subject: `CN=${name}`, issuer: "CN=Example Trust R4,O=Example Trust", names: [name], names_total: 1, not_before_unix: ends - 90 * DAY, not_after_unix: ends, key: "ECDSA P-256", signature: "ECDSA-SHA384", self_signed: false, ca: false, more: 1 };
    // As the server decides it: less than a quarter of its time is left.
    return [{ type: "certificate", certificate, flags: left < 90 / 4 ? [{ flag: "certificate_expires_soon", severity: "low" }] : [] }];
}

function itemsOf(h: Host): Item[] {
    const waits = listeners(h).map((l): Item => ({
        type: "listener", flags: l.exposure === "any" && EXPOSED[l.port] ? [EXPOSED[l.port]!] : [],
        listener: { proto: l.protocol, address: l.address, port: l.port, scope: l.exposure === "any" ? "all" : "loopback", service: NAMES[l.port], programs: l.owners.map((o) => ({ name: o.name ?? "", user: o.user ?? "", unit: o.unit })) },
    }));
    const rules = rulesOf(h).length;
    return [
        { type: "firewall", firewall: { family: "ipv4", state: "default_deny", backend: "nftables", rules }, flags: [] },
        { type: "firewall", firewall: { family: "ipv6", state: "default_deny", backend: "nftables", rules }, flags: [] },
        ...waits,
        { type: "resolver", resolver: { address: "192.0.2.53", scope: "private", path: "/etc/resolv.conf", line: 2 }, flags: [] },
        { type: "resolver_file", resolver_file: { path: "/etc/resolv.conf", mode: 0o644, uid: 0 }, flags: [] },
        { type: "setting", setting: { name: "search", value: "example.com", path: "/etc/resolv.conf", line: 1 }, flags: [] },
        ...certificates(h),
    ];
}

const placeOf = ({ listener, certificate }: Item) =>
    listener ? `${listener.proto} ${listener.address}:${listener.port}, the port of ${listener.service}, open in ${listener.programs?.[0]?.name}` : certificate ? `${certificate.path}, ${certificate.subject}, expires ${iso(certificate.not_after_unix!).slice(0, 10)}` : "";

export const networkSecurity: Audit<Item & { user?: string }> = { name: "network_security", path: "network-security", list: "items", items: itemsOf, type: (i) => i.type, evidence: placeOf, counts: { trusted_authorities: 142 } };

export const networkSecurityRoutes = auditRoutes(networkSecurity);
