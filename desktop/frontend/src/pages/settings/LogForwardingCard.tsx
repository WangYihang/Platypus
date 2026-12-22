import { useState } from "react";
import { useTranslation } from "react-i18next";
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
    const { t } = useTranslation("logs");
    const [value, setValue] = useState<LogForwardLevel>(level);
    const [saving, setSaving] = useState(false);

    const change = async (next: LogForwardLevel) => {
        const prev = value;
        setValue(next);
        setSaving(true);
        try {
            await setProjectLogForwardLevel(projectID, next);
            toast.success(t("settings.saved", { level: t(`level.${next}`) }));
            await onChanged();
        } catch (e) {
            setValue(prev);
            toast.error(t("settings.error", { error: humanizeError(e) }));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Card header={t("settings.title")}>
            <SettingRow label={t("settings.label")} description={t("settings.note")} htmlFor="log-level" borderless>
                <OptionSelect
                    id="log-level"
                    size="sm"
                    className="min-w-32"
                    value={value}
                    disabled={saving}
                    options={LOG_FORWARD_LEVELS.map((l) => ({ value: l, label: t(`level.${l}`) }))}
                    onChange={(v) => void change(v as LogForwardLevel)}
                />
            </SettingRow>
        </Card>
    );
}
