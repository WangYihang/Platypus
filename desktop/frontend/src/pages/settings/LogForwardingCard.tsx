import { useState } from "react";
import { useT } from "@/i18n";
import { toast } from "sonner";

import Card from "../../components/Card";
import {
    LOG_FORWARD_LEVELS,
    LogForwardLevel,
} from "../../lib/api/hostLogs";
import { setProjectLogForwardLevel } from "../../lib/api/projects";
import { humanizeError } from "../../lib/humanizeError";
import OptionSelect from "@/components/OptionSelect";
import SettingRow from "@/components/SettingRow";

interface Props {
    projectID: string;
    level: LogForwardLevel;
    /** Called after a successful change so the shell re-reads the project. */
    onChanged: () => void | Promise<void>;
}

// LogForwardingCard sets the project's agent log forwarding level
// (#418). The server pushes the new level to every connected agent
// on the spot, so no reinstall is needed.
export default function LogForwardingCard({ projectID, level, onChanged }: Props) {
    const t = useT();
    const [value, setValue] = useState<LogForwardLevel>(level);
    const [saving, setSaving] = useState(false);

    const change = async (next: LogForwardLevel) => {
        const prev = value;
        setValue(next);
        setSaving(true);
        try {
            await setProjectLogForwardLevel(projectID, next);
            toast.success(t("logs:settings.saved", { level: t(`logs:level.${next}`) }));
            await onChanged();
        } catch (e) {
            setValue(prev);
            toast.error(t("logs:settings.error", { error: humanizeError(e) }));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Card header={t("logs:settings.title")}>
            <SettingRow label={t("logs:settings.label")} description={t("logs:settings.note")} htmlFor="log-level" borderless>
                <OptionSelect
                    id="log-level"
                    size="sm"
                    className="min-w-32"
                    value={value}
                    disabled={saving}
                    options={LOG_FORWARD_LEVELS.map((l) => ({ value: l, label: t(`logs:level.${l}`) }))}
                    onChange={(v) => void change(v as LogForwardLevel)}
                />
            </SettingRow>
        </Card>
    );
}
