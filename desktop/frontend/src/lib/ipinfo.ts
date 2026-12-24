import type { Host, RemoteIpInfo } from "./api";

export type HostAddresses = Pick<
    Host,
    | "public_ipv4"
    | "public_ipv4_info"
    | "public_ipv6"
    | "public_ipv6_info"
    | "public_ip"
    | "public_ip_info"
    | "egress_ip"
    | "egress_ip_info"
>;

/**
 * publicAddress is the address a host has on the internet: the one its
 * agent found out, IPv4 first, else the one its link comes from. A private
 * address is not one. The server goes by the same rule, for notifications
 * and the map (ipinfo.Public in internal/ipinfo).
 */
export function publicAddress(h: HostAddresses): { ip: string; info?: RemoteIpInfo } | undefined {
    for (const [ip, info] of [
        [h.public_ipv4, h.public_ipv4_info],
        [h.public_ipv6, h.public_ipv6_info],
        [h.public_ip, h.public_ip_info],
        [h.egress_ip, h.egress_ip_info],
    ] as const) {
        if (ip && !info?.is_private && !info?.is_loopback) return { ip, info };
    }
    return undefined;
}

export interface IpAttribution {
    /** "中国 · 福建省 · 福州市" */
    place: string;
    isp: string;
    /** Both in one line, "中国 · 福建省 · 福州市 · 中国电信". */
    text: string;
}

/**
 * ipAttribution is where an address is and whose it is, as every page and
 * notification writes it. What is not known is left out, and so is what
 * would only be said again: a city named like its province ("北京市"), an
 * ISP named like the place. Each part is "" when there is nothing to say.
 */
export function ipAttribution(info?: RemoteIpInfo | null): IpAttribution {
    const { country, province, city, isp = "" } = info ?? {};
    const places = [...new Set([country, province, city].filter(Boolean))];
    const place = places.join(" · ");
    const known = place === isp || places.includes(isp) ? "" : isp;
    return { place, isp: known, text: [place, known].filter(Boolean).join(" · ") };
}

/**
 * countryFlag is the emoji of a country's flag, from its ISO code. An older
 * ip2region file has no code, so there is no flag then. Windows has no such
 * emoji and shows the two letters.
 */
export function countryFlag(code?: string): string | undefined {
    if (!code || !/^[A-Z]{2}$/.test(code)) return undefined;
    return String.fromCodePoint(...Array.from(code, (c) => c.charCodeAt(0) - 0x41 + 0x1f1e6));
}
