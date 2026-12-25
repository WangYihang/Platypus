import { TriangleAlert } from "lucide-react";

import { markColor } from "@/layout/theme";
import type { HostCount } from "@/lib/api";
import { severityTone } from "@/lib/severity";

import { openAlerts } from "./placeName";
import { useT } from "@/i18n";

/** How many open alerts there are at a place, with a mark in the colour of the worst. */
export default function OpenAlerts({ count }: { count: HostCount }) {
    useT();
    return (
        <span title={openAlerts(count)} className="flex items-center justify-end gap-1.5 text-text-primary tabular-nums">
            <TriangleAlert aria-hidden className="size-3.5 shrink-0" style={{ color: markColor(severityTone(count.worst_alert ?? "info")) }} />
            {count.alerts}
        </span>
    );
}
