import type { HostCount, HostPlace } from "@/lib/api";

/** The name of a place: "苏州市", or its province or country. */
export const placeName = (p: HostPlace) => p.city || p.province || p.country;

/** What the place is in: "江苏省 · 中国". */
export function placeRegion(p: HostPlace): string {
    const around = p.city ? [p.province, p.country] : p.province ? [p.country] : [];
    return around.filter((name) => name && name !== placeName(p)).join(" · ");
}

/** What is not known of the place, if it is more than a city state. */
export function placePrecision(p: HostPlace): string {
    if (p.precision === "country") return "only the country is known";
    return p.precision === "province" && p.province !== p.country ? "city not known" : "";
}

export const hostCount = ({ hosts, online }: HostCount) =>
    `${hosts} ${hosts === 1 ? "host" : "hosts"}, ${online} online`;
