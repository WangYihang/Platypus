import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import type { TerminalRecording } from "@/lib/api";

import RecordingThumbnail from "./RecordingThumbnail";

// RecordingDetail is a still of a recording, beneath its row, with what
// the row has no room for.
export default function RecordingDetail({ rec, onPreview }: { rec: TerminalRecording; onPreview: () => void }) {
    return (
        <div className="grid items-start gap-4 md:grid-cols-[20rem_minmax(0,1fr)]">
            {rec.status !== "recording" && rec.size_bytes > 0 && (
                <RecordingThumbnail projectId={rec.project_id} recordingId={rec.id} onClick={onPreview} />
            )}
            <DataList
                items={[
                    ...(rec.summary ? [{ label: "Summary", value: rec.summary }] : []),
                    ...(rec.error_message ? [{ label: "Error", value: rec.error_message }] : []),
                    { label: "Started", value: new Date(rec.started_at).toLocaleString() },
                    { label: "Ended", value: rec.ended_at && new Date(rec.ended_at).toLocaleString() },
                    { label: "Shell", value: rec.shell && <Mono>{rec.shell}</Mono> },
                    { label: "Terminal", value: `${rec.cols} × ${rec.rows}` },
                ]}
            />
        </div>
    );
}
