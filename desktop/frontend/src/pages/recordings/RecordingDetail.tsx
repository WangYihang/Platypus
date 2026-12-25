import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import type { TerminalRecording } from "@/lib/api";

import RecordingThumbnail from "./RecordingThumbnail";
import { locale, useT } from "@/i18n";

// RecordingDetail is a still of a recording, beneath its row, with what
// the row has no room for.
export default function RecordingDetail({ rec, onPreview }: { rec: TerminalRecording; onPreview: () => void }) {
    const t = useT();
    return (
        <div className="grid items-start gap-4 md:grid-cols-[20rem_minmax(0,1fr)]">
            {rec.kind === "terminal" && rec.status !== "recording" && rec.size_bytes > 0 && (
                <RecordingThumbnail projectId={rec.project_id} recordingId={rec.id} onClick={onPreview} />
            )}
            <DataList
                items={[
                    ...(rec.summary ? [{ label: t("recordings:summary"), value: rec.summary }] : []),
                    ...(rec.error_message ? [{ label: t("common:column.error"), value: rec.error_message }] : []),
                    { label: t("common:column.started"), value: new Date(rec.started_at).toLocaleString(locale()) },
                    { label: t("common:column.ended"), value: rec.ended_at && new Date(rec.ended_at).toLocaleString(locale()) },
                    { label: t("recordings:column.shell"), value: rec.shell && <Mono>{rec.shell}</Mono> },
                    { label: t("recordings:terminal"), value: `${rec.cols} × ${rec.rows}` },
                ]}
            />
        </div>
    );
}
