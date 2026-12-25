import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import PointerMark from "@/desktop/PointerMark";
import { type Place, placeOf } from "@/desktop/place";
import { DesktopPlayer as Player, type PlayerState } from "@/desktop/player";
import { DesktopRecording, type Input, inputOf } from "@/desktop/recording";
import { useT } from "@/i18n";
import { fetchDesktopInput, fetchDesktopPart } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import KeyStrip from "@/playback/KeyStrip";
import PlayBar from "@/playback/PlayBar";
import { captionsAt, captionsOf } from "@/playback/keys";

interface Props {
    projectId: string;
    recordingId: string;
}

/** DesktopPlayer plays the recording of a desktop (#645). */
export default function DesktopPlayer({ projectId, recordingId }: Props) {
    const t = useT();
    const access = useAccess(projectId);
    const withKeys = access.can("recordings:read-input");
    const loaded = useQuery({
        queryKey: qk.desktopRecording(projectId, recordingId, withKeys),
        queryFn: async () => {
            const [recording, input] = await Promise.all([
                DesktopRecording.open((range) =>
                    fetchDesktopPart(projectId, recordingId, "last" in range ? `-${range.last}` : `${range.from}-${range.to - 1}`),
                ),
                fetchDesktopInput(projectId, recordingId, withKeys).then(inputOf),
            ]);
            return { recording, input };
        },
        enabled: access.known,
        // It never changes, and each look at the input is in the activity log.
        staleTime: Infinity,
        gcTime: 0,
    });
    if (!loaded.data) return <StateView state="loading" what={t("recordings:recording")} error={loaded.error} onRetry={loaded.refetch} />;
    return <Screen {...loaded.data} withKeys={withKeys} />;
}

function Screen({ recording, input, withKeys }: { recording: DesktopRecording; input: Input[]; withKeys: boolean }) {
    const t = useT();
    const whole = useRef<HTMLDivElement>(null);
    const at = useRef<HTMLDivElement>(null);
    const player = useRef<Player | null>(null);
    const [state, setState] = useState<PlayerState>({ ms: 0, playing: false, loading: true });
    const [place, setPlace] = useState<Place>({ scale: 1, left: 0, top: 0 });
    const [length, setLength] = useState(1);
    const [error, setError] = useState<unknown>(null);
    const [speed, setSpeed] = useState(1);
    const [skipPauses, setSkipPauses] = useState(true);
    const [showKeys, setShowKeys] = useState(true);
    const incomplete = useMemo(() => recording.stretches(), [recording]);
    const people = useMemo(() => input.map((person) => ({ ...person, captions: captionsOf(person.keys) })), [input]);
    // The player reads these for each frame, so a new one has them too.
    const options = useRef({ speed, skipPauses });
    useEffect(() => {
        options.current = { speed, skipPauses };
    }, [speed, skipPauses]);

    useEffect(() => {
        const element = at.current;
        if (!element) return;
        let gone = false;
        const times = input.flatMap(({ keys, pointer }) => [...keys, ...pointer]).map((e) => e.ms).sort((a, b) => a - b);
        const change = (next: PlayerState) => {
            setState(next);
            setPlace(placeOf(element));
        };
        // noVNC fits its picture first.
        const resized = new ResizeObserver(() => requestAnimationFrame(() => setPlace(placeOf(element))));
        resized.observe(element);
        Player.open(element, recording, times, { options: () => options.current, change, error: setError }).then((opened) => {
            if (gone) return opened.close();
            player.current = opened;
            setLength(opened.length);
        }, setError);
        return () => {
            gone = true;
            resized.disconnect();
            player.current?.close();
            player.current = null;
            element.replaceChildren();
        };
    }, [recording, input]);

    if (error) return <StateView state="error" what={t("recordings:recording")} error={error} />;
    const { ms } = state;
    const here = incomplete.find(({ first, last }) => first <= ms && ms < last);
    // One acts at a time.
    const typed = showKeys ? people.map(({ name, captions }) => ({ name, shown: captionsAt(captions, ms, speed) })).findLast(({ shown }) => shown.length > 0) : undefined;
    return (
        <div ref={whole} className="grid gap-3 [&:fullscreen]:grid-rows-[1fr_auto] [&:fullscreen]:bg-background [&:fullscreen]:p-3">
            <div className="relative h-[60vh] min-h-60 overflow-hidden rounded-lg bg-surface in-[:fullscreen]:h-full">
                <div ref={at} role="img" aria-label={t("recordings:playback.screen")} className="size-full" />
                {people.map(({ name, from, until, pointer }) => from <= ms && ms <= until && <PointerMark key={from} events={pointer} ms={ms} speed={speed} name={name} {...place} />)}
                {typed && <KeyStrip shown={typed.shown} by={typed.name} />}
                {here && (
                    <div className="absolute top-2 left-2 rounded-md bg-popover">
                        <Badge tone="warning">{t(here.why === "gap" ? "recordings:playback.gap" : "recordings:playback.thinned")}</Badge>
                    </div>
                )}
                {state.loading && (
                    <div className="absolute inset-0 grid place-items-center">
                        <StateView state="loading" what={t("recordings:recording")} />
                    </div>
                )}
            </div>
            <PlayBar
                ms={ms}
                length={length}
                playing={state.playing}
                speed={speed}
                skipPauses={skipPauses}
                keys={withKeys ? { shown: showKeys, onChange: setShowKeys } : undefined}
                busy={recording.blocks}
                incomplete={incomplete}
                onPlay={() => (state.playing ? player.current?.pause() : player.current?.play())}
                onSeek={(to) => player.current?.seek(to)}
                onSpeed={setSpeed}
                onSkipPauses={setSkipPauses}
                onFullScreen={() => void whole.current?.requestFullscreen()}
            />
            {incomplete.length > 0 && <p className="text-xs text-warning">{t("recordings:playback.incomplete")}</p>}
            {!withKeys && <p className="text-xs text-text-secondary">{t("recordings:playback.keysHidden")}</p>}
        </div>
    );
}
