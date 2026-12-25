import { TriangleAlert } from "lucide-react";

import type { PlacedHosts } from "@/components/hostmap/cluster";
import HostMap from "@/components/hostmap/HostMap";
import { placeName } from "@/components/hostmap/placeName";
import StatusDot from "@/components/StatusDot";
import { useT } from "@/i18n";
import { markColor } from "@/layout/theme";
import { severityRank, severityTone } from "@/lib/severity";

const ROWS = 5;
const NONE: string[] = [];
const ignore = () => undefined;

/** The map, and beside it in large letters the places where something is wrong. */
export default function MapView({ places, zoom }: { places: PlacedHosts[]; zoom: number }) {
    const t = useT();
    const wrong = places
        .filter((p) => p.alerts > 0 || p.online < p.hosts)
        .sort((a, b) => severityRank(b.worst_alert) - severityRank(a.worst_alert) || b.alerts - a.alerts);
    return (
        <div className="flex h-full">
            <div className="min-w-0 flex-1">
                <HostMap places={places} selected={NONE} onOpen={ignore} kind="flat" wall={zoom} />
            </div>
            {wrong.length > 0 && (
                <ul className="w-66 shrink-0 border-l border-border px-8 py-2">
                    {wrong.slice(0, ROWS).map((p) => (
                        <li key={p.id} className="flex h-20 flex-col justify-center gap-1 border-b border-border last:border-b-0">
                            <span className="truncate text-lg font-semibold">{placeName(p)}</span>
                            <span className="flex gap-4 text-base text-text-secondary tabular-nums">
                                {p.alerts > 0 && (
                                    <span className="flex items-center gap-1.5">
                                        <TriangleAlert aria-hidden className="size-4" style={{ color: markColor(severityTone(p.worst_alert ?? "info")) }} />
                                        {t("bigScreen:alertsThere", { count: p.alerts })}
                                    </span>
                                )}
                                {p.online < p.hosts && (
                                    <span className="flex items-center gap-1.5">
                                        <StatusDot tone="neutral" />
                                        {t("bigScreen:offlineThere", { count: p.hosts - p.online })}
                                    </span>
                                )}
                            </span>
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}
