import { Pause, Play } from "lucide-react";

import CheckboxLabel from "@/components/CheckboxLabel";
import IconButton from "@/components/IconButton";
import OptionSelect from "@/components/OptionSelect";
import { Slider } from "@/components/ui/slider";
import { useT } from "@/i18n";

const SPEEDS = [0.5, 1, 2, 4, 8];

/** "1:02:03" of a time in ms. */
export function clock(ms: number): string {
    const s = Math.floor(ms / 1000);
    const two = (n: number) => String(n).padStart(2, "0");
    return `${s >= 3600 ? Math.floor(s / 3600) + ":" : ""}${s >= 3600 ? two(Math.floor(s / 60) % 60) : Math.floor(s / 60)}:${two(s % 60)}`;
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
    busy: readonly { first: number; last: number }[];
    onPlay: () => void;
    onSeek: (ms: number) => void;
    onSpeed: (speed: number) => void;
    onSkipPauses: (skip: boolean) => void;
}

/** PlayBar is what a recording is played with. */
export default function PlayBar({ ms, length, playing, speed, skipPauses, keys, busy, onPlay, onSeek, onSpeed, onSkipPauses }: Props) {
    const t = useT();
    const part = (at: number) => `${(100 * Math.min(at, length)) / length}%`;
    return (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <IconButton
                label={t(playing ? "recordings:playback.pause" : "recordings:playback.play")}
                icon={playing ? <Pause /> : <Play />}
                onClick={onPlay}
            />
            <div className="relative h-6 min-w-60 flex-1">
                <div className="absolute inset-x-0 top-2 h-2 overflow-hidden rounded-sm bg-surface-hover">
                    {busy.map(({ first, last }) => (
                        <span
                            key={first}
                            className="absolute inset-y-0 min-w-px bg-text-muted/40"
                            style={{ left: part(first), width: part(last - first) }}
                        />
                    ))}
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
                className="w-auto"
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
        </div>
    );
}
