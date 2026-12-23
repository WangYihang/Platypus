import { useEffect } from "react";
import { Download, X } from "lucide-react";

import Mono from "../../components/Mono";
import { font, palette, radius, space } from "../../layout/theme";
import { TerminalRecording } from "../../lib/api";
import { formatBytes } from "../../lib/format";
import { Button } from "@/components/ui/button";

import RecordingPlayer from "./RecordingPlayer";
import { formatDuration } from "./format";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

interface Props {
    rec: TerminalRecording;
    projectId: string;
    onClose: () => void;
    onDownload: () => void;
}

// Vanilla fixed-position modal — Radix Dialog's focus trap interacts
// badly with the asciinema player's keyboard handler and freezes the
// page. We manage just Escape-to-close + body scroll lock.
export default function PreviewOverlay({ rec, projectId, onClose, onDownload }: Props) {
    const t = useT();
    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (e.key === "Escape") onClose();
        };
        document.addEventListener("keydown", onKey);
        const prevOverflow = document.body.style.overflow;
        document.body.style.overflow = "hidden";
        return () => {
            document.removeEventListener("keydown", onKey);
            document.body.style.overflow = prevOverflow;
        };
    }, [onClose]);

    const hostLabel = rec.host_alias || rec.host_hostname || rec.host_id || "—";

    return (
        // Backdrop: clicking the dimmed area outside the modal closes
        // it. We CANNOT block child-click bubbling with stopPropagation
        // on the inner content — asciinema-player (Solid.js)
        // delegates click events at the document level (see
        // delegateEvents() in node_modules/asciinema-player/dist/
        // opts-*.js). Stopping propagation kills the player's own
        // click bubble before it reaches document, which silently
        // breaks the big "Play" overlay (the bug fixed here: click
        // does nothing, no error). Instead we gate close on the
        // event target being the backdrop itself, so descendants'
        // clicks reach document normally.
        <div
            data-testid="recording-preview"
            onClick={(e) => {
                if (e.target === e.currentTarget) onClose();
            }}
            style={{
                position: "fixed",
                inset: 0,
                background: palette.overlay,
                zIndex: 50,
                display: "flex",
                alignItems: "center",
                justifyContent: "center",
                padding: space[6],
            }}
        >
            <div
                style={{
                    width: "min(960px, 100%)",
                    maxHeight: "90vh",
                    overflow: "auto",
                    background: palette.surface,
                    border: `1px solid ${palette.border}`,
                    borderRadius: radius.md,
                    display: "flex",
                    flexDirection: "column",
                }}
            >
                <div
                    style={{
                        display: "flex",
                        alignItems: "flex-start",
                        gap: space[3],
                        padding: `${space[4]} ${space[5]}`,
                        borderBottom: `1px solid ${palette.border}`,
                    }}
                >
                    <div style={{ flex: 1, minWidth: 0 }}>
                        <div
                            style={{
                                fontWeight: 600,
                                fontSize: font.size.base,
                                color: palette.textPrimary,
                                marginBottom: 4,
                                overflow: "hidden",
                                textOverflow: "ellipsis",
                                whiteSpace: "nowrap",
                            }}
                            title={rec.title || rec.id}
                        >
                            {rec.title || <Mono>{rec.id.slice(0, 12)}</Mono>}
                        </div>
                        <div style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                            {rec.username ? (
                                <Trans
                                    k="recordings:userOnHost"
                                    values={{ user: rec.username, host: hostLabel }}
                                    parts={{ host: <Mono /> }}
                                />
                            ) : (
                                <Mono>{hostLabel}</Mono>
                            )}
                            {` · ${formatDuration(rec.duration_ms)} · ${formatBytes(rec.size_bytes)}`}
                        </div>
                    </div>
                    <Button
                        type="button"
                        onClick={onClose}
                        aria-label={t("common:actions.close")}
                        size="icon-sm"
                        variant="ghost"
                    >
                        <X className="size-4" />
                    </Button>
                </div>
                <div style={{ padding: space[4] }}>
                    <RecordingPlayer
                        projectId={projectId}
                        recordingId={rec.id}
                        autoPlay={false}
                    />
                </div>
                <div
                    style={{
                        display: "flex",
                        justifyContent: "flex-end",
                        gap: space[2],
                        padding: `${space[3]} ${space[5]}`,
                        borderTop: `1px solid ${palette.border}`,
                    }}
                >
                    <Button variant="outline" onClick={onDownload}>
                        <Download className="size-3.5" /> {t("recordings:downloadCast")}
                    </Button>
                    <Button onClick={onClose}>{t("common:actions.close")}</Button>
                </div>
            </div>
        </div>
    );
}
