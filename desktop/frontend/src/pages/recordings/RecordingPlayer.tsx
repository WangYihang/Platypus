import { useEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";

import { font, palette, radius, space } from "../../layout/theme";
import { authFetch } from "../../lib/auth";
import { humanizeError } from "../../lib/humanizeError";
import { loadAsciinemaPlayer } from "./asciinemaLoader";

interface Props {
    projectId: string;
    recordingId: string;
    autoPlay?: boolean;
}

// RecordingPlayer mounts an asciinema-player instance that plays back
// the recording's .cast bytes. Implementation details that took some
// hunting to get stable:
//
//   - The cast is fetched as TEXT (via authFetch) and handed to the
//     player as `{ data: text }`. The earlier blob-URL approach made
//     the player's internal fetch race with our blob lifecycle and
//     in some browsers triggered range requests that hung the page
//     once playback started.
//   - We pass NO terminal-size options. The cast file's header has
//     authoritative cols/rows; passing different ones via options
//     can cause the player's auto-fit pass to thrash on layout.
//   - We pass NO fit / theme / idleTimeLimit options. Defaults are
//     fine and the explicit values were correlated with the runaway
//     CPU loop reported on the Recordings page.
//   - We do NOT host this inside a Radix Dialog. The dialog's focus
//     trap + the player's keyboard handler interact poorly and the
//     page becomes unresponsive once playback starts. The parent
//     opens us inside a plain fixed-position overlay instead.
export default function RecordingPlayer({ projectId, recordingId, autoPlay = false }: Props) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const playerRef = useRef<{ dispose?: () => void } | null>(null);
    const [error, setError] = useState<string | null>(null);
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

                // poster: "npt:0:0.5" tells the player to replay the
                // first half-second of the cast and render the
                // resulting terminal state as a static frame BEFORE
                // the user clicks Play. Without it the preview area
                // is just a black rectangle (the asciinema-player
                // default — empty terminal grid) and the timer
                // shows "--:--" because init() runs lazily on the
                // first play click. The poster forces init now,
                // so the timer label can render the real duration
                // (e.g. "0:00 / 0:37") immediately and the operator
                // can see *what* they're about to play.
                //
                // 0.5 s is a compromise: long enough to capture the
                // initial prompt + first command echo on most
                // sessions, short enough not to spoil the recording
                // or take meaningful time to render.
                created = api.create(
                    { data: text },
                    containerRef.current,
                    { autoPlay, poster: "npt:0:0.5" },
                );
                playerRef.current = created;
                setLoading(false);
            } catch (e) {
                if (cancelled) return;
                setError(humanizeError(e));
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
                <div
                    style={{
                        position: "absolute",
                        inset: 0,
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "center",
                        gap: space[2],
                        color: palette.textMuted,
                        fontSize: font.size.xs,
                        zIndex: 1,
                        background: palette.surface,
                        borderRadius: radius.md,
                    }}
                >
                    <Loader2 className="size-4 animate-spin" />
                    Loading player…
                </div>
            )}
            {error && (
                <div
                    style={{
                        padding: `${space[3]} ${space[4]}`,
                        color: palette.danger,
                        fontSize: font.size.sm,
                        background: palette.surface,
                        borderRadius: radius.md,
                    }}
                >
                    {error}
                </div>
            )}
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
