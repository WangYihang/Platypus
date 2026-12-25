import { Suspense } from "react";
import { Download, Keyboard } from "lucide-react";

import Mono from "../../components/Mono";
import { TerminalRecording } from "../../lib/api";
import { formatBytes } from "../../lib/format";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { cn } from "@/lib/cn";

import RecordingPlayer from "./RecordingPlayer";
import { formatDuration } from "./format";
import Trans from "@/i18n/Trans";
import { useT, withTexts } from "@/i18n";
import { personName } from "@/lib/personName";

const DesktopPlayer = lazyPart(withTexts(() => import("./DesktopPlayer"), "recordings"));

interface Props {
    rec: TerminalRecording;
    projectId: string;
    onClose: () => void;
    onDownload: () => void;
    onDownloadWithInput?: () => void;
}

// PreviewOverlay plays a recording over the list. Nothing in it may stop a
// click on its way up: asciinema-player listens on the document.
export default function PreviewOverlay({ rec, projectId, onClose, onDownload, onDownloadWithInput }: Props) {
    const t = useT();
    const desktop = rec.kind === "desktop";
    const hostLabel = rec.host_alias || rec.host_hostname || rec.host_id || "—";

    return (
        <Dialog open onOpenChange={(open) => !open && onClose()}>
            <DialogContent
                data-testid="recording-preview"
                className={cn("max-h-[90vh] grid-cols-[minmax(0,1fr)]", desktop ? "sm:max-w-[min(1600px,calc(100%-3rem))]" : "sm:max-w-[min(960px,calc(100%-3rem))]")}
            >
                <DialogHeader className="pr-8">
                    <DialogTitle className="truncate" title={rec.title || rec.id}>
                        {rec.title || <Mono>{desktop ? rec.shell : rec.id.slice(0, 12)}</Mono>}
                    </DialogTitle>
                    <DialogDescription className="text-xs">
                        {rec.username ? (
                            <Trans
                                k="recordings:userOnHost"
                                values={{ user: personName(t, rec.username), host: hostLabel }}
                                parts={{ host: <Mono /> }}
                            />
                        ) : (
                            <Mono>{hostLabel}</Mono>
                        )}
                        {rec.host_user && (
                            <>
                                {" · "}
                                <Trans k="common:asHostUser" values={{ user: rec.host_user }} parts={{ user: <Mono /> }} />
                            </>
                        )}
                        {` · ${formatDuration(rec.duration_ms)} · ${formatBytes(rec.size_bytes)}`}
                    </DialogDescription>
                </DialogHeader>
                <div>
                    {desktop ? (
                        <Suspense fallback={<StateView state="loading" what={t("recordings:recording")} />}>
                            <DesktopPlayer projectId={projectId} recordingId={rec.id} />
                        </Suspense>
                    ) : (
                        <RecordingPlayer projectId={projectId} recordingId={rec.id} autoPlay={false} />
                    )}
                </div>
                <DialogFooter>
                    {!desktop && (
                        <Button variant="outline" onClick={onDownload}>
                            <Download className="size-3.5" /> {t("recordings:downloadCast")}
                        </Button>
                    )}
                    {!desktop && onDownloadWithInput && (
                        <Button variant="outline" onClick={onDownloadWithInput}>
                            <Keyboard className="size-3.5" /> {t("recordings:downloadWithInput")}
                        </Button>
                    )}
                    <Button onClick={onClose}>{t("common:actions.close")}</Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
