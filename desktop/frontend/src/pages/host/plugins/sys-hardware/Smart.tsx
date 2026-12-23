import { useQuery } from "@tanstack/react-query";

import CopyBlock from "@/components/CopyBlock";
import type { DataListItem } from "@/components/DataList";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { type BlockDevice, type DiskHealth, hostHardware } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { list, text } from "../shared/details";
import { counters, installSmartctl, missing, smartGaps } from "./parts";

// What disks say about themselves (SMART).

const readAt = (h: DiskHealth) => (h.read_at_unix ? fromNow(new Date(h.read_at_unix * 1000)) : undefined);

// HealthCell never says that a disk is healthy when that is not known.
export function HealthCell({ health: h }: Pick<BlockDevice, "health">) {
    if (!h) return null;
    const none = missing(h);
    if (h.passed === undefined) {
        return (
            <span className="text-text-muted" title={none?.why}>
                {none?.short ?? "Not known"}
            </span>
        );
    }
    return (
        <span className="inline-flex flex-wrap items-center gap-1" title={none?.why}>
            <Badge tone={h.passed ? "neutral" : "critical"}>{h.passed ? "Passed" : "Failing"}</Badge>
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
    const limit = h.temperature_limit_c ? `, its limit is ${h.temperature_limit_c} °C` : "";
    return [
        ...text("Health", why && `${why}${h.detail ? `: ${h.detail}` : ""}`),
        ...text("Values from", readAt(h)),
        ...text("Its own test", h.passed !== undefined && (h.passed ? "Passed" : "It expects to fail")),
        ...number("Temperature", h.temperature_c, (n) => `${n} °C${limit}`),
        ...number("Wear", h.wear_percent, (n) => `${n} % of the writes it is made for`),
        ...number("Spare blocks", h.spare_percent, (n) => `${n} %, its limit is ${h.spare_limit_percent ?? 0} %`),
        ...number("Powered on", h.power_on_hours, (n) => `${n} hours`),
        ...counters(h),
        ...list("All values", h.attributes?.map((a) => `${a.id ? `${a.id} ` : ""}${a.name}: ${a.value}`) ?? null),
    ];
}

// SmartNotice says what to do on the host to read the health of its disks.
export function SmartNotice({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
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
        <Alert tone="warning" title="The health of some disks is not known">
            {gaps.map((g) => (
                <div key={g.reason} className="grid gap-2">
                    <p>{`${g.why} (${g.disks} ${g.disks === 1 ? "disk" : "disks"}).`}</p>
                    {(g.reason === "not_installed" || g.reason === "too_old") &&
                        (install ? <CopyBlock text={install} /> : <p>Install the package smartmontools on the host.</p>)}
                </div>
            ))}
        </Alert>
    );
}
