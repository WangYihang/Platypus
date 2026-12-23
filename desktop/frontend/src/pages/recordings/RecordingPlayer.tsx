import { useEffect, useRef, useState } from "react";

import { authFetch } from "../../lib/auth";
import { loadAsciinemaPlayer } from "./asciinemaLoader";
import StateView from "@/components/StateView";
import { useT } from "@/i18n";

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
    const playerRef = useRef<{ dispose?: () => void } | null>(null);
    const [error, setError] = useState<unknown>(null);
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        let cancelled = false;
        let created: { dispose?: () => void } | null = null;
        const container = containerRef.current;
        // Synchronising with the asciinema player, which is created into a DOM node and
        // disposed on unmount.
        // oxlint-disable-next-line react/set-state-in-effect
        setLoading(true);
        setError(null);

        void (async () => {
            try {
                const [api, resp] = await Promise.all([
                    loadAsciinemaPlayer(),
                    authFetch(
                        `/api/v1/projects/${projectId}/recordings/${recordingId}/cast`,
                    ),
                ]);
                const text = await resp.text();
                if (cancelled || !containerRef.current) return;

                // The poster shows the first half second before play, usually the prompt.
                // Without it the area is black and the duration unknown, as the player
                // starts only at the first click.
                created = api.create(
                    { data: text },
                    containerRef.current,
                    { autoPlay, poster: "npt:0:0.5" },
                );
                playerRef.current = created;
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
    }, [projectId, recordingId, autoPlay]);

    return (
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
        </div>
    );
}
