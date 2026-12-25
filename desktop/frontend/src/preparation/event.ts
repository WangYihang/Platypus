import type { ActivityItem } from "@/lib/api";
import { t } from "@/i18n";

import type { Sign } from "@/components/StateSign";
import { lasted, nameOf, reasonOf } from "./words";

// What the activities say of a preparation (internal/operations/preparation.go).
type Meta = Partial<{
    round: string;
    kind: "first" | "upgrade";
    total: number;
    done: number;
    duration_ms: number;
    plugin_id: string;
    code: string;
    message: string;
}>;

const metaOf = ({ meta }: ActivityItem): Meta => (meta && typeof meta === "object" ? meta : {});

/** The entry of a preparation in words; nothing for any other. */
export function preparationTitle(a: ActivityItem): string | undefined {
    const m = metaOf(a);
    if (a.action === "host.prepare_retry") return t("prepare:event.retry");
    if (a.action === "host.prepare_failed") return t("prepare:event.failed", { name: nameOf(m.plugin_id ?? ""), reason: reasonOf({ code: m.code, error: m.message }) });
    if (a.action !== "host.prepared") return undefined;
    const { done = 0, total = 0 } = m;
    const time = lasted(m.duration_ms ?? 0);
    if (done < total) return t("prepare:event.partly", { done, total, time });
    return t(m.kind === "upgrade" ? "prepare:event.upgrade" : "prepare:event.first", { count: done, time });
}

export const preparationSign = (a: ActivityItem): Sign | undefined =>
    a.action === "host.prepare_failed" || (a.action === "host.prepared" && a.outcome !== "success") ? "failed" : a.action === "host.prepared" ? "done" : undefined;

/** The plugin that the entry is of, if one failed. */
export const failedPlugin = (a: ActivityItem) => (a.action === "host.prepare_failed" ? metaOf(a).plugin_id : undefined);

/** The round in the log of the host that the entry is of. */
export const roundOf = (a: ActivityItem) => (a.action.startsWith("host.prepare") ? metaOf(a).round : undefined);
