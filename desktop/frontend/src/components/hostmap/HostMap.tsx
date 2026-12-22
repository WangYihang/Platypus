import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { Globe, Locate, Map as MapIcon, Minus, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { usePreference } from "@/lib/preferences";
import { useMediaQuery } from "@/lib/useMediaQuery";

import { type Cluster, cluster, clusterScale, labels, type PlacedHosts } from "./cluster";
import { MapEngine } from "./engine";
import PlaceMarker from "./PlaceMarker";
import { fit, focus, zoom } from "./projection";
import { useGestures } from "./useGestures";

const ZOOM_STEP = 1.8;

/**
 * HostMap shows places on a flat map or a globe. selected are the ids of
 * the places that are open: the map moves to them. onOpen gets the places
 * of the marker that was pressed.
 */
export default function HostMap({
    places,
    selected,
    onOpen,
    children,
}: {
    places: readonly PlacedHosts[];
    selected: readonly string[];
    onOpen: (places: PlacedHosts[]) => void;
    children?: ReactNode;
}) {
    const [kind, setKind] = usePreference("ui.hosts.map");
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
        const e = new MapEngine(canvas.current!, still, (s) => setScale(clusterScale(s)));
        const show = ({ width, height }: { width: number; height: number }) => {
            if (width === 0 || height === 0) return;
            const first = e.size.width === 0;
            e.resize({ width, height });
            if (!first) return;
            e.show(fit(weighted(latest.current.places), e.size, latest.current.globe));
            if (latest.current.globe) e.turn();
        };
        const observer = new ResizeObserver(([entry]) => show(entry.contentRect));
        observer.observe(frame.current!);
        show(frame.current!.getBoundingClientRect());
        setEngine(e);
        return () => {
            observer.disconnect();
            e.destroy();
        };
    }, [still]);
    useGestures(frame, engine);

    const open = selected.join("\n");
    const shown = useRef({ open, globe });
    useEffect(() => {
        const was = shown.current;
        shown.current = { open, globe };
        if (!engine || (was.open === open && was.globe === globe)) return;
        const all = latest.current.places;
        const points = all.filter((p) => open.split("\n").includes(p.id)).map((p) => p.at);
        if (points.length > 0) engine.flyTo(focus(points, engine.view, engine.size, globe));
        else if (was.globe !== globe) engine.flyTo(fit(weighted(all), engine.size, globe));
    }, [engine, open, globe]);

    const clusters = useMemo(() => cluster(places, scale), [places, scale]);
    const named = useMemo(() => labels(clusters, scale), [clusters, scale]);
    const zoomBy = (factor: number) => engine?.flyTo(zoom(engine.view, factor, 0, 0, engine.size));

    return (
        <div className="relative size-full overflow-clip bg-rail">
            {/* The keyboard moves the map; the markers above it are buttons. */}
            <div
                ref={frame}
                role="group"
                tabIndex={0}
                aria-label="Map of the hosts. Arrow keys move it, plus and minus zoom, 0 shows all hosts."
                className="absolute inset-0 cursor-grab touch-none select-none focus-visible:-outline-offset-2 active:cursor-grabbing"
                onKeyDown={(e) => {
                    if (!engine || e.target !== e.currentTarget || e.ctrlKey || e.metaKey || e.altKey) return;
                    const step = PAN_KEYS[e.key];
                    if (step) engine.pan(...step);
                    else if (e.key === "+" || e.key === "=") zoomBy(ZOOM_STEP);
                    else if (e.key === "-") zoomBy(1 / ZOOM_STEP);
                    else if (e.key === "0") engine.flyTo(fit(weighted(places), engine.size, globe));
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
                            labelled={named.has(c)}
                            onOpen={(opened: Cluster) => onOpen(opened.places)}
                        />
                    ))}
            </div>
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                aria-label="Map projection"
                className="absolute top-3 left-3 bg-main"
                value={kind}
                onValueChange={(v) => v && setKind(v as typeof kind)}
            >
                <ToggleGroupItem value="flat">
                    <MapIcon />
                    Flat
                </ToggleGroupItem>
                <ToggleGroupItem value="globe">
                    <Globe />
                    Globe
                </ToggleGroupItem>
            </ToggleGroup>
            <div className="absolute top-3 right-3 flex flex-col gap-1 [&>*]:bg-main">
                <MapButton label="Zoom in" onClick={() => zoomBy(ZOOM_STEP)} icon={<Plus />} />
                <MapButton label="Zoom out" onClick={() => zoomBy(1 / ZOOM_STEP)} icon={<Minus />} />
                <MapButton
                    label="Show all hosts"
                    onClick={() => engine?.flyTo(fit(weighted(places), engine.size, globe))}
                    icon={<Locate />}
                />
            </div>
            {children}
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

function MapButton({ label, icon, onClick }: { label: string; icon: ReactNode; onClick: () => void }) {
    return (
        <Button variant="outline" size="icon-sm" aria-label={label} title={label} onClick={onClick}>
            {icon}
        </Button>
    );
}
