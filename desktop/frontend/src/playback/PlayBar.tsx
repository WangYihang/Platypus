import { Maximize, Pause, Play } from "lucide-react";

import CheckboxLabel from "@/components/CheckboxLabel";
import IconButton from "@/components/IconButton";
import OptionSelect from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import { Slider } from "@/components/ui/slider";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";

const SPEEDS = [0.5, 1, 2, 4, 8];

/** "1:02:03" of a time in ms. */
export function clock(ms: number): string {
    const s = Math.floor(ms / 1000);
    const two = (n: number) => String(n).padStart(2, "0");
    return `${s >= 3600 ? Math.floor(s / 3600) + ":" : ""}${s >= 3600 ? two(Math.floor(s / 60) % 60) : Math.floor(s / 60)}:${two(s % 60)}`;
}

interface Stretch {
    first: number;
    last: number;
}

interface Props {
    ms: number;
    length: number;
    playing: boolean;
    speed: number;
    skipPauses: boolean;
    /** Left out if there are none to show. */
    keys?: { shown: boolean; onChange: (shown: boolean) => void };
    /** When something happened, to be marked on the line. */
    busy: readonly Stretch[];
    /** Where the recording is not complete. */
    incomplete: readonly Stretch[];
    onPlay: () => void;
    onSeek: (ms: number) => void;
    onSpeed: (speed: number) => void;
    onSkipPauses: (skip: boolean) => void;
    onFullScreen: () => void;
}

/** PlayBar is what a recording is played with. */
export default function PlayBar({ ms, length, playing, speed, skipPauses, keys, busy, incomplete, onPlay, onSeek, onSpeed, onSkipPauses, onFullScreen }: Props) {
    const t = useT();
    const playName = t(playing ? "recordings:playback.pause" : "recordings:playback.play");
    const part = (at: number) => `${(100 * Math.min(at, length)) / length}%`;
    const mark = ({ first, last }: Stretch, color: string) => (
        <span key={`${color} ${first}`} className={cn("absolute inset-y-0 min-w-px", color)} style={{ left: part(first), width: part(last - first) }} />
    );
    return (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <Tooltip>
                <TooltipTrigger asChild>
                    <Button type="button" size="icon-sm" variant="ghost" aria-label={playName} onClick={onPlay}>
                        {playing ? <Pause /> : <Play />}
                    </Button>
                </TooltipTrigger>
                {/* That of the browser would stand on the picture. */}
                <TooltipContent side="bottom">{playName}</TooltipContent>
            </Tooltip>
            <div className="relative h-6 min-w-60 flex-1">
                <div className="absolute inset-x-0 top-2 h-2 overflow-hidden rounded-sm bg-surface-hover">
                    {busy.map((stretch) => mark(stretch, "bg-text-muted/40"))}
                    {incomplete.map((stretch) => mark(stretch, "bg-warning"))}
                    <span className="absolute inset-y-0 left-0 bg-primary/50" style={{ width: part(ms) }} />
                </div>
                <Slider
                    className="absolute inset-0"
                    aria-label={t("recordings:playback.position")}
                    aria-valuetext={clock(ms)}
                    min={0}
                    max={length}
                    step="any" // with another one, the end is out of reach
                    value={ms}
                    onChange={(e) => onSeek(Number(e.target.value))}
                />
            </div>
            <span className="text-xs text-text-secondary tabular-nums">
                {clock(ms)} / {clock(length)}
            </span>
            <OptionSelect
                size="sm"
                // Its list would be behind a full screen.
                className="w-auto in-[:fullscreen]:hidden"
                aria-label={t("recordings:playback.speed")}
                value={String(speed)}
                onChange={(value) => onSpeed(Number(value))}
                options={SPEEDS.map((value) => ({ value: String(value), label: `${value}×` }))}
            />
            <CheckboxLabel checked={skipPauses} onChange={onSkipPauses}>
                {t("recordings:playback.skipPauses")}
            </CheckboxLabel>
            {keys && (
                <CheckboxLabel checked={keys.shown} onChange={keys.onChange}>
                    {t("recordings:playback.showKeys")}
                </CheckboxLabel>
            )}
            <IconButton label={t("recordings:playback.fullScreen")} icon={<Maximize />} onClick={onFullScreen} />
        </div>
    );
}
