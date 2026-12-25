import { useEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import { markColor, palette } from "@/layout/theme";
import { cn } from "@/lib/cn";
import { severityRank, severityTone } from "@/lib/severity";

import type { Cluster } from "./cluster";
import type { MapEngine } from "./engine";
import { LABEL_GAP } from "./labels";
import { hostCount, listed, placeName, openAlerts, placePrecision } from "./placeName";
import { t, useT } from "@/i18n";

/** Pixels across, by the number of hosts. */
const sizeOf = (hosts: number) => (hosts === 1 ? 14 : Math.min(26 + 4 * Math.log2(hosts), 52));

export function clusterName(c: Cluster): string {
    const others = c.places.length - 1;
    const place = placeName(c.main);
    if (others > 0) return listed(t, t("topology:places.andMore", { count: others, place }), hostCount(c), openAlerts(c));
    return listed(t, place, placePrecision(c.main), hostCount(c), openAlerts(c));
}

/**
 * PlaceMarker is a place, or several close together, at its position on
 * the map: a ring that is green for the share of the hosts online and grey
 * for the rest, around their number. A badge counts the open alerts, in the
 * colour of the worst, which the ring has too from medium upwards. The engine
 * moves it.
 */
export default function PlaceMarker({
    engine,
    cluster,
    selected,
    onOpen,
}: {
    engine: MapEngine;
    cluster: Cluster;
    selected: boolean;
    onOpen: (cluster: Cluster) => void;
}) {
    // clusterName gives its words in the current language.
    useT();
    const element = useRef<HTMLDivElement>(null);
    const label = useRef<HTMLSpanElement>(null);
    const { main, hosts, online, alerts, worst_alert } = cluster;
    const [lon, lat] = main.at;
    const size = sizeOf(hosts);
    // Further out on a small marker, which it would cover.
    const badge = hosts === 1 ? 2 : 7;
    const tone = severityTone(worst_alert ?? "info");
    const ring = severityRank(worst_alert) >= severityRank("medium") ? markColor(tone) : palette.success;
    useEffect(
        () => engine.add({ at: [lon, lat], element: element.current!, label: label.current!, size, hosts }),
        [engine, lon, lat, size, hosts],
    );

    const share = (online / hosts) * 100;
    const name = clusterName(cluster);
    const approximate = cluster.places.length === 1 && placePrecision(main) !== "";
    return (
        <div ref={element} className="absolute top-0 left-0 size-0">
            {approximate && (
                <span
                    aria-hidden
                    className="absolute size-16 -translate-1/2 rounded-pill border border-dashed border-border-strong bg-text-primary/5"
                />
            )}
            {online > 0 && (
                <span aria-hidden className="absolute -translate-1/2 motion-reduce:hidden">
                    <span className="map-pulse block rounded-pill opacity-40" style={{ width: size, height: size, background: ring }} />
                </span>
            )}
            <Button
                variant="ghost"
                aria-label={name}
                aria-pressed={selected}
                title={name}
                onClick={() => onOpen(cluster)}
                className="absolute size-auto min-h-6 min-w-6 -translate-1/2 rounded-pill p-0 hover:bg-transparent"
            >
                <span
                    className={cn("block rounded-pill p-[3px]", selected && "ring-2 ring-text-primary ring-offset-2 ring-offset-main")}
                    style={{
                        width: size,
                        height: size,
                        background: `conic-gradient(${ring} ${share}%, ${palette.textMuted} 0)`,
                    }}
                >
                    <span
                        className={cn(
                            "flex size-full items-center justify-center rounded-pill text-xs font-semibold tabular-nums",
                            hosts === 1 && online === 1 ? "bg-transparent" : "bg-main",
                            online > 0 ? "text-text-primary" : "text-text-muted",
                        )}
                    >
                        {hosts > 1 && hosts}
                    </span>
                </span>
                {alerts > 0 && (
                    <span
                        className={cn(
                            "absolute box-content flex h-4 min-w-4 items-center justify-center rounded-pill border-2 border-main px-0.5 text-xs leading-none font-semibold tabular-nums",
                            tone === "critical" ? "text-on-solid" : "text-brand-fg",
                        )}
                        style={{ left: `calc(50% + ${size / 2 - badge}px)`, bottom: `calc(50% + ${size / 2 - badge - 2}px)`, background: markColor(tone) }}
                    >
                        {alerts}
                    </span>
                )}
            </Button>
            {/* The engine shows it where it has room. */}
            <span
                ref={label}
                aria-hidden
                className="pointer-events-none absolute -translate-x-1/2 text-xs whitespace-nowrap text-text-primary opacity-0 transition-opacity [-webkit-text-stroke:4px_var(--color-main)] [paint-order:stroke]"
                style={{ top: size / 2 + LABEL_GAP }}
            >
                {placeName(main)}
            </span>
        </div>
    );
}
