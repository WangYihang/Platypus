import type { HostCount, HostPlace } from "@/lib/api";
import { type T, t } from "@/i18n";
import { severityLabel } from "@/lib/severity";

/** The name of a place: "苏州市", or its province or country. */
export const placeName = (p: HostPlace) => p.city || p.province || p.country;

/** What the place is in: "江苏省 · 中国". */
export function placeRegion(p: HostPlace): string {
    const around = p.city ? [p.province, p.country] : p.province ? [p.country] : [];
    return around.filter((name) => name && name !== placeName(p)).join(" · ");
}

/** What is not known of the place, if it is more than a city state. */
export function placePrecision(p: HostPlace): string {
    if (p.precision === "country") return t("topology:places.countryOnly");
    return p.precision === "province" && p.province !== p.country ? t("topology:places.cityUnknown") : "";
}

export const hostCount = ({ hosts, online }: HostCount) => t("topology:places.hosts", { count: hosts, online });

/** The open alerts there: "2 open alerts, the worst is high", or nothing. */
export const openAlerts = ({ alerts, worst_alert }: HostCount) =>
    worst_alert ? t("topology:places.alerts", { count: alerts, worst: severityLabel(worst_alert) }) : "";

/** Joins what there is of a place: "苏州市, 3 hosts, 2 online". */
export const listed = (t: T, ...parts: (string | undefined)[]) => parts.filter(Boolean).join(t("common:comma"));
