import { CircleOff } from "lucide-react";

import { Alert } from "@/components/ui/alert";
import type { ListRecordingsResponse } from "../../lib/api";
import { t } from "@/i18n";

/** The recording settings a recordings list reports (#519). */
export type RecordingPolicy = Pick<ListRecordingsResponse, "recording_enabled" | "retention_days">;

// emptyRecordingsDescription is the empty-state copy of the Recordings
// page: it must not promise recordings while recording is turned off.
export function emptyRecordingsDescription(policy?: RecordingPolicy): string {
    if (policy?.recording_enabled === false) {
        return t("recordings:empty.off");
    }
    return t("recordings:empty.description");
}

// RecordingPolicyNotice tells the operator what the server's recording
// settings (Admin → Server settings → Terminal recordings, #519) mean for this
// page: that new sessions are not being recorded, or how long recordings are
// kept, and that they can have passwords in them. Renders nothing while the list
// (policy) has not loaded.
export default function RecordingPolicyNotice({ policy }: { policy?: RecordingPolicy }) {
    if (!policy) return null;
    const days = policy.retention_days ?? 0;
    if (policy.recording_enabled !== false) {
        return (
            <p data-testid="recording-policy-notice" className="text-sm text-text-secondary">
                {days > 0 ? t("recordings:policy.kept", { count: days }) : t("recordings:policy.forever")}
            </p>
        );
    }
    return (
        <Alert
            data-testid="recording-policy-notice"
            tone="warning"
            icon={<CircleOff className="text-warning" />}
            title={t("recordings:policy.off")}
        >
            <p>{t("recordings:policy.offWhy")}</p>
            {days > 0 && (
                <p>
                    {t("recordings:policy.retention", { count: days })}
                </p>
            )}
        </Alert>
    );
}
