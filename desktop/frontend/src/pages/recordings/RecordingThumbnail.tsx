import { useEffect, useRef, useState } from "react";

import { authFetch } from "../../lib/auth";
import { font, palette, radius } from "../../layout/theme";
import { loadAsciinemaPlayer } from "./asciinemaLoader";
import { useT } from "@/i18n";

interface Props {
    projectId: string;
    recordingId: string;
    // Card click → open the full-size preview modal. Clicking the
    // thumbnail itself routes through here too (the inner player is
    // pointer-events:none so it can't intercept).
    onClick: () => void;
    // Aspect ratio (width / height) for the thumbnail box. Defaults to
    // 16:9 which matches how a typical terminal session reads when
    // squashed into a card.
    aspect?: number;
}

// A still of a recording for its card, from the first 1.5 s.
//
// It is loaded when the card comes into view, and the placeholder keeps the height. The
// player has no option without controls, so the CSS below hides them, and pointer-events:
// none leaves the click to the card. No fit: "width", which leaves a letterbox.
export default function RecordingThumbnail({
    projectId,
    recordingId,
    onClick,
    aspect = 16 / 9,
}: Props) {
    const t = useT();
    const containerRef = useRef<HTMLDivElement | null>(null);
    const playerRef = useRef<{ dispose?: () => void } | null>(null);
    const [visible, setVisible] = useState(false);
    const [failed, setFailed] = useState(false);

    // 1) Lazy-mount: flip `visible` on the first IntersectionObserver
    //    fire that says "in viewport". Disconnect immediately after
    //    so the heavy load only ever happens once per card.
    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;
        if (typeof IntersectionObserver === "undefined") {
            // SSR / very old browsers — just mount eagerly.
            // Synchronising with IntersectionObserver. This branch is the fallback for environments
            // that have none.
            // oxlint-disable-next-line react/set-state-in-effect
            setVisible(true);
            return;
        }
        const io = new IntersectionObserver(
            (entries) => {
                for (const e of entries) {
                    if (e.isIntersecting) {
                        setVisible(true);
                        io.disconnect();
                        return;
                    }
                }
            },
            // 200 px rootMargin pre-mounts cards just below the
            // fold so they're ready by the time scroll reveals them.
            { rootMargin: "200px" },
        );
        io.observe(el);
        return () => io.disconnect();
    }, []);

    // 2) Once visible, fetch the cast and create a player with the
    //    poster baked in. Standard cleanup on unmount / re-mount.
    useEffect(() => {
        if (!visible) return;
        let cancelled = false;
        // Captured at setup rather than read from the refs at
        // teardown — see RecordingPlayer for the same reasoning: the
        // refs reflect the newest run, the cleanup belongs to this one.
        let created: { dispose?: () => void } | null = null;
        const container = containerRef.current;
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
                created = api.create(
                    { data: text },
                    containerRef.current,
                    {
                        autoPlay: false,
                        poster: "npt:0:1.5",
                    },
                );
                playerRef.current = created;
            } catch {
                if (cancelled) return;
                setFailed(true);
            }
        })();
        return () => {
            cancelled = true;
            try {
                created?.dispose?.();
            } catch {
                /* ignore */
            }
            if (playerRef.current === created) playerRef.current = null;
            if (container) container.innerHTML = "";
        };
    }, [visible, projectId, recordingId]);

    return (
        <button
            type="button"
            className="recording-thumbnail"
            onClick={onClick}
            aria-label={t("recordings:preview")}
            style={{
                position: "relative",
                display: "block",
                width: "100%",
                aspectRatio: String(aspect),
                background: palette.main,
                border: `1px solid ${palette.border}`,
                borderRadius: radius.sm,
                overflow: "hidden",
                cursor: "pointer",
                padding: 0,
            }}
        >
            <div
                ref={containerRef}
                style={{
                    position: "absolute",
                    inset: 0,
                    // Block the inner player from swallowing the
                    // click — the card-level button owns the gesture.
                    pointerEvents: "none",
                    // The player paints a control bar + start-overlay
                    // we don't want here. Hide them with scoped CSS
                    // selectors so we don't disturb the full-size
                    // preview's chrome elsewhere on the page.
                }}
            />
            {failed && (
                <span
                    style={{
                        position: "absolute",
                        inset: 0,
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "center",
                        color: palette.textMuted,
                        fontSize: font.size.xs,
                    }}
                >
                    {t("recordings:noPreview")}
                </span>
            )}
            {/* Scoped controls hider. The full-size player keeps its
                chrome because RecordingPlayer doesn't render under
                `.recording-thumbnail`. */}
            <style>{`
                .recording-thumbnail .ap-control-bar { display: none !important; }
                .recording-thumbnail .ap-overlay-start { display: none !important; }
                .recording-thumbnail .ap-wrapper { width: 100%; height: 100%; }
                .recording-thumbnail .ap-player { width: 100% !important; height: 100% !important; }
            `}</style>
        </button>
    );
}
