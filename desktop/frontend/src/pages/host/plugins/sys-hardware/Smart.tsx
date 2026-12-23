import { useQuery } from "@tanstack/react-query";

import CopyBlock from "@/components/CopyBlock";
import type { DataListItem } from "@/components/DataList";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { t, useT, word } from "@/i18n";
import { type BlockDevice, type DiskHealth, hostHardware } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { list, text } from "../shared/details";
import { counters, installSmartctl, missing, smartGaps, words } from "./parts";

// What disks say about themselves (SMART).

const readAt = (h: DiskHealth) => (h.read_at_unix ? fromNow(new Date(h.read_at_unix * 1000)) : undefined);

// HealthCell never says that a disk is healthy when that is not known.
export function HealthCell({ health: h }: Pick<BlockDevice, "health">) {
    const t = useT();
    if (!h) return null;
    const none = missing(h);
    if (h.passed === undefined) {
        return (
            <span className="text-text-muted" title={none?.why}>
                {none?.short ?? t("hardware:health.notKnown")}
            </span>
        );
    }
    return (
        <span className="inline-flex flex-wrap items-center gap-1" title={none?.why}>
            <Badge tone={h.passed ? "neutral" : "critical"}>{t(h.passed ? "hardware:health.passed" : "hardware:health.failing")}</Badge>
            {readAt(h) && <span className="text-xs text-text-muted">{readAt(h)}</span>}
        </span>
    );
}

export const wear = (h?: DiskHealth) => (h?.wear_percent === undefined ? undefined : `${h.wear_percent} %`);

// number is an item for a value that may be 0, left out when it is not known.
const number = (label: string, n: number | undefined, say: (n: number) => string) => (n === undefined ? [] : text(label, say(n)));

/** The health of a disk, in its details. */
export function healthItems(h?: DiskHealth): DataListItem[] {
    if (!h) return [];
    const why = missing(h)?.why;
    const limit = h.temperature_limit_c;
    const hours = h.power_on_hours;
    return [
        ...text(t("hardware:disk.health"), why && (h.detail ? t("hardware:health.why", { why, detail: h.detail }) : why)),
        ...text(t("hardware:health.readAt"), readAt(h)),
        ...text(
            t("hardware:health.ownTest"),
            h.passed !== undefined && t(h.passed ? "hardware:health.passed" : "hardware:health.expectsToFail"),
        ),
        ...number(t("hardware:disk.temperature"), h.temperature_c, (n) =>
            limit ? t("hardware:health.degreesOf", { n, limit }) : t("hardware:health.degrees", { n }),
        ),
        ...number(t("hardware:disk.wear"), h.wear_percent, (percent) => t("hardware:health.wornBy", { percent })),
        ...number(t("hardware:health.spare"), h.spare_percent, (percent) =>
            t("hardware:health.spareLeft", { percent, limit: h.spare_limit_percent ?? 0 }),
        ),
        ...number(t("hardware:health.poweredOn"), hours, (count) => t("hardware:health.hours", { count })),
        ...counters(h),
        ...list(
            t("hardware:health.allValues"),
            h.attributes?.map((a) => t("hardware:health.attribute", { name: words(a.id, a.name) ?? "", value: a.value })) ?? null,
        ),
    ];
}

// SmartNotice says what to do on the host to read the health of its disks.
export function SmartNotice({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const t = useT();
    const { host, sysInfo } = useHostContext();
    const { data } = useQuery({
        queryKey: [...qk.hostHardware(projectID, hostID), "smart"],
        queryFn: () => hostHardware.list(projectID, hostID, { type: ["disk"], limit: 200 }),
        enabled: active,
    });
    const gaps = smartGaps(data?.items ?? []);
    if (gaps.length === 0) return null;
    const known = { ...host, ...sysInfo };
    const install = installSmartctl(`${known.platform_family ?? ""} ${known.platform ?? ""}`);
    return (
        <Alert tone="warning" title={t("hardware:gaps.title")}>
            {gaps.map((g) => (
                <div key={g.reason} className="grid gap-2">
                    <p>{t("hardware:gaps.reason", { why: word("hardware:missing.why", g.reason), count: g.disks })}</p>
                    {(g.reason === "not_installed" || g.reason === "too_old") &&
                        (install ? <CopyBlock text={install} /> : <p>{t("hardware:gaps.install")}</p>)}
                </div>
            ))}
        </Alert>
    );
}
