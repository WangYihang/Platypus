import { type KeyboardEvent, useRef } from "react";

import { useT } from "@/i18n";
import { preferenceDefaults, usePreference } from "@/lib/preferences";
import { useSeamDrag } from "@/lib/useSeamDrag";

/** The menu of a host has it, and only the left one of two shows its own: w-58. */
export const SIDEBAR_WIDTH = 232;

const MIN = 30;
const MAX = 70;
const KEY_STEP = 2;
const clamp = (percent: number) => Math.round(Math.max(MIN, Math.min(MAX, percent)) * 10) / 10;

export function usePairWidth() {
    const [width, setWidth] = usePreference("ui.hosts.pairWidth");
    return [clamp(width), setWidth] as const;
}

/** The line between two hosts side by side, which sets their widths. */
export default function PairSeam({ width, setWidth }: { width: number; setWidth: (percent: number) => void }) {
    const t = useT();
    const seam = useRef<HTMLDivElement>(null);
    const onDrag = useSeamDrag((e) => {
        const box = seam.current?.parentElement?.getBoundingClientRect();
        if (box) setWidth(clamp(((e.clientX - box.left - SIDEBAR_WIDTH) / (box.width - SIDEBAR_WIDTH)) * 100));
    });
    const onKey = (e: KeyboardEvent) => {
        const step = { ArrowLeft: -KEY_STEP, ArrowRight: KEY_STEP }[e.key];
        if (!step) return;
        e.preventDefault();
        setWidth(clamp(width + step));
    };
    return (
        <div
            ref={seam}
            role="separator"
            aria-orientation="vertical"
            aria-label={t("layout:hostTabs.width")}
            aria-valuenow={Math.round(width)}
            aria-valuemin={MIN}
            aria-valuemax={MAX}
            tabIndex={0}
            onPointerDown={onDrag}
            onKeyDown={onKey}
            onDoubleClick={() => setWidth(preferenceDefaults["ui.hosts.pairWidth"])}
            style={{ left: `calc(${SIDEBAR_WIDTH}px + (100% - ${SIDEBAR_WIDTH}px) * ${width / 100})` }}
            className="absolute inset-y-0 z-10 w-2 -translate-x-1/2 cursor-col-resize touch-none before:absolute before:inset-y-0 before:left-1/2 before:w-px before:bg-border hover:bg-ring/40 focus-visible:bg-ring/60 focus-visible:outline-none"
        />
    );
}
