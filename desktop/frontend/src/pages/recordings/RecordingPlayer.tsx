import { type RefObject, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

import { type AsciinemaPlayer, loadAsciinemaPlayer } from "./asciinemaLoader";
import CheckboxLabel from "@/components/CheckboxLabel";
import StateView from "@/components/StateView";
import { t as translate, useT } from "@/i18n";
import { fetchRecordingCastBlob } from "@/lib/api";
import { useAccess } from "@/lib/useAccess";
import KeyStrip from "@/playback/KeyStrip";
import { type Caption, captionsAt, captionsOf } from "@/playback/keys";
import { type Typist, terminalKeys, terminalMarks } from "@/playback/terminalKeys";

interface Props {
    projectId: string;
    recordingId: string;
    autoPlay?: boolean;
}

// Plays a recording. What keeps the player from hanging the page:
//
//   - the cast is given as text; a blob URL caused range requests
//   - no terminal size, which is in the cast; another one makes it thrash
//   - no fit, theme or idleTimeLimit, which came with a busy loop
//   - no Radix dialog around it, whose focus trap fights its keyboard handler
export default function RecordingPlayer({ projectId, recordingId, autoPlay = false }: Props) {
    const t = useT();
    const containerRef = useRef<HTMLDivElement | null>(null);
    const playerRef = useRef<AsciinemaPlayer | null>(null);
    const [error, setError] = useState<unknown>(null);
    const [loading, setLoading] = useState(true);
    const access = useAccess(projectId);
    const { known } = access;
    const withKeys = access.can("recordings:read-input");
    const [captions, setCaptions] = useState<Caption[]>([]);
    const [typists, setTypists] = useState<Typist[]>([]);
    const [incomplete, setIncomplete] = useState(false);
    const [showKeys, setShowKeys] = useState(true);
    // The element that the player shows in full screen: the keys belong into it.
    const [screen, setScreen] = useState<Element | null>(null);

    useEffect(() => {
        if (!known) return;
        let cancelled = false;
        let created: AsciinemaPlayer | null = null;
        const container = containerRef.current;
        // Synchronising with the asciinema player, which is created into a DOM node and
        // disposed on unmount.
        // oxlint-disable-next-line react/set-state-in-effect
        setLoading(true);
        setError(null);

        void (async () => {
            try {
                const [api, text] = await Promise.all([
                    loadAsciinemaPlayer(),
                    fetchRecordingCastBlob(projectId, recordingId, withKeys).then((cast) => cast.text()),
                ]);
                if (cancelled || !containerRef.current) return;

                // The poster shows the first half second before play, usually the prompt.
                // Without it the area is black and the duration unknown, as the player
                // starts only at the first click.
                const marks = terminalMarks(text);
                const labels: [number, string][] = [
                    ...marks.gaps.map((seconds): [number, string] => [seconds, translate("recordings:playback.terminalGap")]),
                    ...marks.typists.map(({ seconds, name }): [number, string] => [seconds, translate("recordings:playback.typing", { name })]),
                ];
                created = api.create(
                    { data: text },
                    containerRef.current,
                    { autoPlay, poster: "npt:0:0.5", markers: labels.sort(([a], [b]) => a - b) },
                );
                setIncomplete(marks.gaps.length > 0);
                setTypists(marks.typists);
                playerRef.current = created;
                setScreen(containerRef.current.querySelector(".ap-wrapper"));
                setCaptions(captionsOf(terminalKeys(text)));
                setLoading(false);
            } catch (e) {
                if (cancelled) return;
                setError(e);
                setLoading(false);
            }
        })();

        // Captured at setup, not read from the ref at teardown. The
        // ref reflects whatever the newest effect run put there, so a
        // cleanup that reads it can dispose the wrong player — or, if
        // a later run has already nulled it, none at all. `container`
        // likewise: React detaches refs around unmount, and the value
        // this run attached to is the one to clear.
        return () => {
            cancelled = true;
            if (created?.dispose) {
                try {
                    created.dispose();
                } catch {
                    // dispose can throw if the player hasn't fully
                    // attached yet; we're tearing down anyway.
                }
            }
            if (playerRef.current === created) playerRef.current = null;
            // Reset the container so a re-mount starts clean.
            if (container) container.innerHTML = "";
        };
    }, [projectId, recordingId, autoPlay, known, withKeys]);

    return (
        <div className="grid grid-cols-1 gap-3">
            <div style={{ position: "relative", width: "100%" }}>
                {loading && (
                    <div className="absolute inset-0 grid place-items-center">
                        <StateView state="loading" what={t("recordings:recording")} />
                    </div>
                )}
                {!!error && <StateView state="error" what={t("recordings:recording")} error={error} />}
                <div
                    ref={containerRef}
                    style={{
                        width: "100%",
                        minHeight: 360,
                    }}
                />
                {showKeys && screen && createPortal(<Keys captions={captions} typists={typists} player={playerRef} />, screen)}
            </div>
            {incomplete && <p className="text-xs text-warning">{t("recordings:playback.terminalIncomplete")}</p>}
            {withKeys ? (
                <CheckboxLabel checked={showKeys} onChange={setShowKeys}>
                    {t("recordings:playback.showKeys")}
                </CheckboxLabel>
            ) : (
                known && <p className="text-xs text-text-secondary">{t("recordings:playback.keysHidden")}</p>
            )}
        </div>
    );
}

/** The player tells nobody its time, so it is asked for each frame. */
function Keys({ captions, typists, player }: { captions: Caption[]; typists: Typist[]; player: RefObject<AsciinemaPlayer | null> }) {
    const [ms, setMs] = useState(0);
    useEffect(() => {
        let next = 0;
        const look = () => {
            setMs(Math.round((player.current?.getCurrentTime() ?? 0) * 1000));
            next = requestAnimationFrame(look);
        };
        look();
        return () => cancelAnimationFrame(next);
    }, [player]);
    // Above the bar of the player.
    return <KeyStrip shown={captionsAt(captions, ms)} by={typists.findLast(({ seconds }) => seconds * 1000 <= ms)?.name} className="bottom-10" />;
}
