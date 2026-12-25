import { type ReactNode, useEffect, useMemo } from "react";
import { useSearchParams } from "react-router-dom";

import { placed } from "@/components/hostmap/cluster";
import { useT } from "@/i18n";
import type { Display } from "@/lib/api";
import { cn } from "@/lib/cn";

import AlertsView from "./AlertsView";
import Footer from "./Footer";
import Header from "./Header";
import MapView from "./MapView";
import Message from "./Message";
import type { Shown } from "./useDisplay";
import { useRotation } from "./useRotation";
import UsageView, { measured } from "./UsageView";
import { useAwake, useShift, useWallZoom } from "./wall";

export type WallView = "map" | "alerts" | "usage" | "hosts";

const EACH_SECONDS = 20;

/** The views that say something of this project. */
export function viewsOf(d: Display): WallView[] {
    const says = { map: d.places.length > 0, alerts: d.alerts.open > 0, usage: measured(d.usage).length > 0 };
    const some = (["map", "alerts", "usage"] as const).filter((v) => says[v]);
    return some.length > 0 ? some : ["hosts"];
}

/** Wall is the page of the big screen, on which nobody clicks. Visitors may see
 *  it: it has no addresses, no people and no commands. */
export default function Wall({ shown, onExit }: { shown: Shown; onExit?: () => void }) {
    const t = useT();
    if (shown.display) return <Views {...shown} display={shown.display} onExit={onExit} />;
    return <Message>{shown.unreached ? t("bigScreen:unreached") : t("bigScreen:connecting")}</Message>;
}

function Views({ display, now, lostSince, onExit }: Shown & { display: Display; onExit?: () => void }) {
    const t = useT();
    const zoom = useWallZoom();
    const shift = useShift();
    useAwake();
    // Another answer with the same views does not begin the time of one anew.
    const names = viewsOf(display).join();
    const views = useMemo(() => names.split(",") as WallView[], [names]);
    const [query] = useSearchParams();
    const seconds = Math.max(3, Number(query.get("seconds")) || EACH_SECONDS);
    const rotation = useRotation<WallView>(views, seconds * 1000);
    const { go, toggle } = rotation;
    const places = useMemo(() => placed(display.places), [display.places]);

    useEffect(() => {
        const keys: Record<string, (() => void) | undefined> = { ArrowLeft: () => go(-1), ArrowRight: () => go(1), " ": toggle, Escape: onExit };
        const press = (e: KeyboardEvent) => {
            const does = keys[e.key];
            if (!does || e.repeat || e.ctrlKey || e.metaKey || e.altKey) return;
            e.preventDefault();
            does();
        };
        window.addEventListener("keydown", press);
        return () => window.removeEventListener("keydown", press);
    });

    const content: Record<WallView, () => ReactNode> = {
        map: () => <MapView places={places} zoom={zoom} />,
        alerts: () => <AlertsView alerts={display.alerts} places={display.places} now={now} />,
        usage: () => <UsageView usage={display.usage} names={display.names} />,
        hosts: () => (
            <p className="flex h-full items-center justify-center text-lg text-text-secondary">
                {display.hosts === 0 ? t("bigScreen:noHosts") : t("bigScreen:nothingToShow")}
            </p>
        ),
    };

    return (
        <main
            data-wall
            aria-label={t("bigScreen:title")}
            className={cn("fixed inset-0 z-50 overflow-hidden bg-rail select-none", !rotation.attended && "cursor-none")}
            style={{ zoom }}
        >
            <div className="flex h-full flex-col" style={{ transform: shift }}>
                <Header display={display} now={now} lostSince={lostSince} />
                {/* Nothing here can be operated: the wall only shows. */}
                <div inert className={cn("relative min-h-0 flex-1", lostSince && "opacity-35 grayscale")}>
                    {rotation.shown && (
                        <div key={rotation.shown} className="absolute inset-0 animate-in duration-500 fade-in">
                            {content[rotation.shown]()}
                        </div>
                    )}
                </div>
                <Footer views={views} rotation={rotation} seconds={seconds} onExit={onExit} />
            </div>
        </main>
    );
}
