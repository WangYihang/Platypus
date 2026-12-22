import { CircleOff, Clock } from "lucide-react";

import { Alert } from "@/components/ui/alert";
import type { ListRecordingsResponse } from "../../lib/api";

/** The recording settings a recordings list reports (#519). */
export type RecordingPolicy = Pick<ListRecordingsResponse, "recording_enabled" | "retention_days">;

// emptyRecordingsDescription is the empty-state copy of the Recordings
// page: it must not promise recordings while recording is turned off.
export function emptyRecordingsDescription(policy?: RecordingPolicy): string {
    if (policy?.recording_enabled === false) {
        return "Terminal recording is turned off, so new shells are not recorded.";
    }
    return "Every interactive shell opened from this project will appear here as an asciinema-compatible recording.";
}

// RecordingPolicyNotice tells the operator what the server's recording
// settings (Admin → Settings → Terminal recordings, #519) mean for this
// page: that new sessions are not being recorded, and when old
// recordings are deleted. Renders nothing for the defaults, or while
// the list (policy) has not loaded.
export default function RecordingPolicyNotice({ policy }: { policy?: RecordingPolicy }) {
    const off = policy?.recording_enabled === false;
    const days = policy?.retention_days ?? 0;
    if (!off && days <= 0) return null;
    return (
        <Alert
            data-testid="recording-policy-notice"
            tone={off ? "warning" : "neutral"}
            icon={off ? <CircleOff className="text-warning" /> : <Clock />}
            title={off ? "Terminal recording is turned off" : "Recordings are kept for a limited time"}
        >
            {off && <p>New terminal sessions are not recorded. Existing recordings stay viewable.</p>}
            {days > 0 && (
                <p>
                    Recordings that started more than {days} day{days === 1 ? "" : "s"} ago are deleted
                    automatically.
                </p>
            )}
        </Alert>
    );
}
