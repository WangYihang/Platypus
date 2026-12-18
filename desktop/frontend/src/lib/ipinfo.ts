import type { RemoteIpInfo } from "./api";

// formatIpLocation pretty-prints an IP's geo attribution, skipping
// empty parts and dropping a repeated city when province == city
// (common for CN municipalities like "北京市 / 北京市"; ip2region
// collapses those by convention but the data isn't always consistent).
export function formatIpLocation(info?: RemoteIpInfo | null): string {
    if (!info) return "";
    const parts: string[] = [];
    if (info.country) parts.push(info.country);
    if (info.province && info.province !== info.country) parts.push(info.province);
    if (info.city && info.city !== info.province) parts.push(info.city);
    return parts.join(" · ");
}
