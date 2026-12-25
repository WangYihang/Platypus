import { type KeyboardEvent, type ReactNode, useMemo, useRef } from "react";
import { ChevronLeft, ChevronRight, Pause, Play } from "lucide-react";
import dayjs from "dayjs";

import OptionSelect from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

import type { Change } from "./model";
import { ALL_SPANS, type Span, SPANS, ticksOf, type Window } from "./spans";
import { clock, day, lasting } from "./words";

interface Props {
    window: Window;
    /** The chosen time; undefined: now. */
    t?: number;
    span: Span;
    changes: readonly Change[];
    /** In place of the changes, if there are too many: how many in each part. */
    counts?: readonly number[];
    /** How many there are, for the height of the marks. */
    hosts: number;
    playing: boolean;
    /** What a film leaves out just now, in ms. */
    skips?: number;
    narrow: boolean;
    /** What is said on the bar where nothing is marked. */
    quiet?: ReactNode;
    onTime: (t: number | undefined) => void;
    onSpan: (span: Span) => void;
    onPlay: () => void;
    onStep: (by: 1 | -1) => void;
    /** Beside the choice of the span. */
    children?: ReactNode;
}

/** The highest mark, up or down, in px. */
const HALF = 17;

/** The time with what changed in it: up is back or another way, down is
 *  offline, a grey line a stop of the server. A mouse, a finger or the arrow keys choose a time. */
export default function TimeBar({ window, t: chosen, span, changes, counts, hosts, playing, skips, narrow, quiet, onTime, onSpan, onPlay, onStep, children }: Props) {
    const t = useT();
    const track = useRef<HTMLDivElement>(null);
    const { from, to } = window;
    const long = to - from;
    const x = (at: number) => `${((at - from) / long) * 100}%`;
    const at = chosen ?? to;
    const { small } = SPANS[span];

    const drag = (clientX: number) => {
        const box = track.current!.getBoundingClientRect();
        onTime(from + Math.min(1, Math.max(0, (clientX - box.left) / box.width)) * long);
    };
    const press = (e: KeyboardEvent) => {
        const by = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : undefined;
        if (by && e.shiftKey) onTime(at + by * small);
        else if (by) onStep(by);
        else if (e.key === "Home") onTime(from);
        else if (e.key === "End") onTime(undefined);
        else if (e.key === " ") onPlay();
        else return;
        e.preventDefault();
    };

    const button = (name: string, key: string, icon: ReactNode, onClick: () => void) => (
        <Button variant="outline" size="icon-sm" aria-label={name} title={key ? `${name} (${key})` : name} onClick={onClick}>
            {icon}
        </Button>
    );
    const right = (
        <div className="flex shrink-0 items-center gap-2 max-md:ml-auto">
            <OptionSelect size="sm" aria-label={t("topology:past.spanLabel")} value={span} onChange={(v) => onSpan(v as Span)} options={ALL_SPANS.map((value) => ({ value, label: t(`topology:past.span.${value}`) }))} />
            {children}
        </div>
    );
    return (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-border px-3 py-2.5 max-md:border-b md:border-t">
            <div className="flex shrink-0 gap-1">
                {button(t("topology:past.previous"), "←", <ChevronLeft />, () => onStep(-1))}
                {button(t(playing ? "topology:past.pause" : "topology:past.play"), "", playing ? <Pause /> : <Play />, onPlay)}
                {button(t("topology:past.next"), "→", <ChevronRight />, () => onStep(1))}
            </div>
            {narrow && right}
            <div aria-hidden className="flex shrink-0 flex-col self-start text-xs leading-4 text-text-muted max-md:hidden">
                <span>{t("topology:past.up")}</span>
                <span>{t("topology:past.down")}</span>
            </div>
            <div className="relative min-w-0 flex-1 max-md:basis-full">
                <div
                    ref={track}
                    role="slider"
                    tabIndex={0}
                    aria-label={t("topology:past.time")}
                    aria-valuemin={from}
                    aria-valuemax={to}
                    aria-valuenow={at}
                    aria-valuetext={chosen === undefined ? t("topology:past.now") : `${day(t, at)} ${clock(at)}`}
                    className="relative h-13 cursor-pointer touch-none rounded-sm outline-none select-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                    onKeyDown={press}
                    onPointerDown={(e) => {
                        e.currentTarget.setPointerCapture(e.pointerId);
                        drag(e.clientX);
                    }}
                    onPointerMove={(e) => e.buttons === 1 && drag(e.clientX)}
                >
                    <div className="absolute inset-x-0 border-t border-border-strong" style={{ top: HALF }} />
                    <Ticks window={window} span={span} narrow={narrow} />
                    <Marks window={window} changes={changes} counts={counts} hosts={hosts} bins={narrow ? 60 : 200} t={chosen} />
                    <span aria-hidden className="absolute -top-1 -ml-px w-0.5 bg-text-primary" style={{ left: x(at), height: 2 * HALF + 8 }}>
                        <span className={cn("absolute -top-0.5 left-1/2 size-2 -translate-x-1/2 rounded-full", chosen === undefined ? "bg-success" : "bg-text-primary")} />
                    </span>
                    {skips !== undefined && (
                        <span className="absolute top-0 rounded-sm bg-main px-1.5 text-xs whitespace-nowrap text-text-secondary" style={at - from < long / 2 ? { left: `calc(${x(at)} + 8px)` } : { right: `calc(100% - ${x(at)} + 8px)` }}>
                            {t("topology:past.skipped", { time: lasting(t, skips) })}
                        </span>
                    )}
                </div>
                {quiet && <p className="absolute top-0 left-2 text-xs text-text-secondary">{quiet}</p>}
            </div>
            {!narrow && right}
        </div>
    );
}

function Ticks({ window, span, narrow }: { window: Window; span: Span; narrow: boolean }) {
    const t = useT();
    const { from, to } = window;
    const { ms } = SPANS[span];
    const words = (at: number) => (ms > SPANS.day.ms ? day(t, at) : span === "minute" ? clock(at) : dayjs(at).format("HH:mm"));
    const long = to - from;
    // A word needs some room to both ends, and to the next one.
    const isSaid = (at: number, i: number) => at - from > long * 0.025 && to - at > long * (narrow ? 0.08 : 0.025) && (!narrow || i % 2 === 0);
    return ticksOf(window, span).map((at, i) => (
        <span key={at} className="absolute top-9 -translate-x-1/2 text-xs whitespace-nowrap text-text-muted tabular-nums" style={{ left: `${((at - from) / long) * 100}%` }}>
            <span className="absolute left-1/2 h-1.5 border-l border-border-strong" style={{ top: HALF - 36 }} />
            {isSaid(at, i) && words(at)}
        </span>
    ));
}

interface MarksProps extends Pick<Props, "window" | "changes" | "counts" | "hosts" | "t"> {
    bins: number;
}
function Marks({ window: { from, to }, changes, counts, hosts, t: chosen, bins: most }: MarksProps) {
    const bins = counts?.length ?? most;
    const marks = useMemo(() => {
        if (counts) return counts.map((n) => ({ moved: n, back: 0, lost: 0, stop: 0 }));
        const all = Array.from({ length: bins }, () => ({ moved: 0, back: 0, lost: 0, stop: 0 }));
        for (const { at, kind } of changes) if (at >= from && at < to) all[Math.floor(((at - from) / (to - from)) * bins)]![kind === "new" ? "back" : kind]++;
        return all;
    }, [counts, changes, bins, from, to]);
    const high = (n: number) => (n === 0 ? 0 : 3 + (HALF - 3) * Math.sqrt(Math.min(1, n / hosts)));
    return marks.map(({ moved, back, lost, stop }, i) =>
        moved + back + lost + stop === 0 ? null : (
            <span
                key={i}
                className={cn("absolute top-0 -ml-0.5 w-1.5", chosen !== undefined && from + (i / bins) * (to - from) > chosen && "opacity-50")}
                style={{ left: `${(i / bins) * 100}%`, height: 2 * HALF + 1 }}
            >
                {stop > 0 && <span className="absolute inset-y-0 left-1/2 -ml-px w-0.5 bg-text-muted" />}
                <span className="absolute inset-x-0 flex flex-col justify-end" style={{ bottom: HALF + 1, height: HALF }}>
                    <span className="bg-text-primary" style={{ height: high(moved) }} />
                    <span className="bg-success" style={{ height: high(back) }} />
                </span>
                <span className="absolute inset-x-0 bg-danger" style={{ top: HALF + 1, height: high(lost) }} />
            </span>
        ),
    );
}
