import { useEffect, useMemo, useRef, useState } from "react";
import { Globe, Map as MapIcon } from "lucide-react";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import ZoomButtons, { ZOOM_STEP } from "@/components/ZoomButtons";
import { cn } from "@/lib/cn";
import { usePreference } from "@/lib/preferences";
import { useMediaQuery } from "@/lib/useMediaQuery";

import { drawCities } from "./cities";
import { type Cluster, cluster, clusterScale, type PlacedHosts } from "./cluster";
import { MapEngine } from "./engine";
import PlaceMarker from "./PlaceMarker";
import { fit, focus, zoom } from "./projection";
import { useGestures } from "./useGestures";
import { useT } from "@/i18n";
import { pressed, useOffered } from "@/lib/shortcuts";

/**
 * HostMap shows places on a flat map or a globe. selected are the ids of
 * the places that are open: the map moves to them. onOpen gets the places
 * of the marker that was pressed. With pageScrolls the map is part of a page
 * that scrolls: the wheel zooms it only with ctrl or cmd, and a finger moves
 * it only sideways. With kind the caller chooses between the two and offers
 * the choice itself. On a wall nobody operates it: it has no buttons, and wall
 * is by how much the page around it is magnified.
 */
export default function HostMap({
    places,
    selected,
    onOpen,
    pageScrolls = false,
    kind: given,
    wall,
}: {
    places: readonly PlacedHosts[];
    selected: readonly string[];
    onOpen: (places: PlacedHosts[]) => void;
    pageScrolls?: boolean;
    kind?: "flat" | "globe";
    wall?: number;
}) {
    const t = useT();
    const [preferred, setKind] = usePreference("ui.hosts.map");
    const kind = given ?? preferred;
    const globe = kind === "globe";
    const still = useMediaQuery("(prefers-reduced-motion: reduce)");
    const frame = useRef<HTMLDivElement>(null);
    const canvas = useRef<HTMLCanvasElement>(null);
    const [engine, setEngine] = useState<MapEngine | null>(null);
    const [scale, setScale] = useState(1);
    // What the map moves to when it changes; new counts do not move it.
    const latest = useRef({ places, globe });
    useEffect(() => {
        latest.current = { places, globe };
    });

    useEffect(() => {
        const e = new MapEngine(canvas.current!, still, (s) => setScale(clusterScale(s)), drawCities, wall);
        const show = ({ width, height }: { width: number; height: number }) => {
            if (width === 0 || height === 0) return;
            const first = e.size.width === 0;
            e.resize({ width, height });
            // Nobody is there to bring back what a smaller map cuts off.
            if (!first && !wall) return;
            e.show(fit(weighted(latest.current.places), e.size, latest.current.globe));
            if (latest.current.globe) e.turn();
        };
        const observer = new ResizeObserver(([entry]) => entry && show(entry.contentRect));
        observer.observe(frame.current!);
        // The bounding box of a page that is magnified is magnified too; the observer's is not.
        if (!wall) show(frame.current!.getBoundingClientRect());
        setEngine(e);
        return () => {
            observer.disconnect();
            e.destroy();
        };
    }, [still, wall]);
    useGestures(frame, engine, pageScrolls);

    const open = selected.join("\n");
    const shown = useRef({ open, globe });
    useEffect(() => {
        const was = shown.current;
        shown.current = { open, globe };
        if (!engine || (was.open === open && was.globe === globe)) return;
        const all = latest.current.places;
        const points = all.filter((p) => open.split("\n").includes(p.id)).map((p) => p.at);
        if (points.length > 0) engine.flyTo(focus(points, engine.view, engine.size, globe, all.map((p) => p.at)));
        // In a small map one would not find back to the others.
        else if (was.globe !== globe || pageScrolls) engine.flyTo(fit(weighted(all), engine.size, globe));
    }, [engine, open, globe, pageScrolls]);

    const clusters = useMemo(() => cluster(places, scale), [places, scale]);
    useOffered("map.move", "map.zoomIn", "map.zoomOut", "map.whole");
    const zoomBy = (factor: number) => engine?.flyTo(zoom(engine.view, factor, 0, 0, engine.size));

    return (
        <div className="relative size-full overflow-clip bg-rail">
            {/* The keyboard moves the map; the markers above it are buttons. */}
            <div
                ref={frame}
                role="group"
                tabIndex={0}
                aria-label={t("topology:map.label")}
                className={cn(
                    "absolute inset-0 cursor-grab select-none focus-visible:-outline-offset-2 active:cursor-grabbing",
                    pageScrolls ? "touch-pan-y" : "touch-none",
                )}
                onKeyDown={(e) => {
                    if (!engine || e.target !== e.currentTarget) return;
                    const step = pressed(e, "map.move") && PAN_KEYS[e.key];
                    if (step) engine.pan(...step);
                    else if (pressed(e, "map.zoomIn")) zoomBy(ZOOM_STEP);
                    else if (pressed(e, "map.zoomOut")) zoomBy(1 / ZOOM_STEP);
                    else if (pressed(e, "map.whole")) engine.flyTo(fit(weighted(places), engine.size, globe));
                    else return;
                    e.preventDefault();
                }}
            >
                <canvas ref={canvas} aria-hidden className="absolute size-full" />
                {engine &&
                    clusters.map((c) => (
                        <PlaceMarker
                            key={c.main.id}
                            engine={engine}
                            cluster={c}
                            selected={c.places.some((p) => selected.includes(p.id))}
                            onOpen={(opened: Cluster) => onOpen(opened.places)}
                        />
                    ))}
            </div>
            {!given && (
                <ToggleGroup
                    type="single"
                    variant="outline"
                    size="sm"
                    aria-label={t("topology:map.projection")}
                    className="absolute top-3 left-3 bg-main"
                    value={kind}
                    onValueChange={(v) => v && setKind(v as typeof kind)}
                >
                    <ToggleGroupItem value="flat">
                        <MapIcon />
                        {t("topology:map.flat")}
                    </ToggleGroupItem>
                    <ToggleGroupItem value="globe">
                        <Globe />
                        {t("topology:map.globe")}
                    </ToggleGroupItem>
                </ToggleGroup>
            )}
            {!wall && (
                <ZoomButtons
                    all={t("topology:map.showAll")}
                    onZoom={zoomBy}
                    onAll={() => engine?.flyTo(fit(weighted(places), engine.size, globe))}
                />
            )}
        </div>
    );
}

const PAN_KEYS: Record<string, [dx: number, dy: number]> = {
    ArrowLeft: [60, 0],
    ArrowRight: [-60, 0],
    ArrowUp: [0, 60],
    ArrowDown: [0, -60],
};

const weighted = (places: readonly PlacedHosts[]) => places.map((p) => ({ at: p.at, weight: p.hosts }));
