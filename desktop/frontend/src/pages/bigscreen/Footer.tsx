import { ChevronLeft, ChevronRight, Maximize, Pause, Play, X } from "lucide-react";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import type { useRotation } from "./useRotation";
import { useFullscreen } from "./wall";
import type { WallView } from "./Wall";

interface Props {
    views: readonly WallView[];
    rotation: ReturnType<typeof useRotation<WallView>>;
    seconds: number;
    /** Without it there is nowhere to go, only out of the full screen. */
    onExit?: () => void;
}

/** The names of the views, each below a line that fills while it is shown, and
 *  the controls while somebody moves the mouse. */
export default function Footer({ views, rotation: { shown, go, paused, stopped, attended, toggle }, seconds, onExit }: Props) {
    const t = useT();
    const fullscreen = useFullscreen();
    const leave = onExit ?? (fullscreen ? () => void document.exitFullscreen() : undefined);
    return (
        <footer className="flex h-12 shrink-0 items-center justify-between gap-6 border-t border-border px-8">
            <ol className="flex gap-3">
                {views.map((v) => (
                    <li key={v} aria-current={v === shown || undefined} className={cn("w-20 text-xs", v === shown ? "text-text-primary" : "text-text-muted")}>
                        <span aria-hidden className="mb-1.5 block h-0.5 overflow-hidden rounded-pill bg-border-strong">
                            {v === shown && (
                                <span
                                    // A line that is full, where nothing may move.
                                    className="big-screen-progress block h-full bg-text-primary"
                                    style={{ animationDuration: `${seconds}s`, animationPlayState: paused ? "paused" : "running" }}
                                />
                            )}
                        </span>
                        {t(`bigScreen:views.${v}`)}
                    </li>
                ))}
            </ol>
            <div className="flex items-center gap-1">
                {paused && (
                    <span role="status" className="mr-3 flex items-center gap-1.5 text-xs text-text-secondary">
                        <Pause aria-hidden className="size-3" />
                        {t("bigScreen:paused")}
                    </span>
                )}
                <div className={cn("flex items-center gap-1 transition-opacity", !attended && "pointer-events-none w-0 overflow-hidden opacity-0")}>
                    <Control label={t("bigScreen:previous")} icon={<ChevronLeft />} onClick={() => go(-1)} />
                    <Control label={stopped ? t("bigScreen:resume") : t("bigScreen:pause")} icon={stopped ? <Play /> : <Pause />} onClick={toggle} />
                    <Control label={t("bigScreen:next")} icon={<ChevronRight />} onClick={() => go(1)} />
                    <span aria-hidden className="mx-1 h-4 w-px bg-border" />
                    {leave ? (
                        <Control label={t("bigScreen:exit")} icon={<X />} onClick={leave} />
                    ) : (
                        <Control label={t("bigScreen:fullscreen")} icon={<Maximize />} onClick={() => void document.documentElement.requestFullscreen?.().catch(() => undefined)} />
                    )}
                </div>
            </div>
        </footer>
    );
}

function Control({ label, icon, onClick }: { label: string; icon: ReactNode; onClick: () => void }) {
    return (
        // Without the focus, or a space would press it and pause as well.
        <Button variant="ghost" size="icon-sm" aria-label={label} title={label} tabIndex={-1} onMouseDown={(e) => e.preventDefault()} onClick={onClick}>
            {icon}
        </Button>
    );
}
