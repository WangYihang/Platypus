import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import Card from "../../components/Card";
import { font, palette, radius, space } from "../../layout/theme";
import {
    LOG_FORWARD_LEVELS,
    LogForwardLevel,
} from "../../lib/api/hostLogs";
import { setProjectLogForwardLevel } from "../../lib/api/projects";
import { humanizeError } from "../../lib/humanizeError";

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
        <Card header={t("settings.title")} padding={5}>
            <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                <label
                    style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: space[4],
                        fontSize: font.size.sm,
                        color: palette.textPrimary,
                    }}
                >
                    {t("settings.label")}
                    <select
                        value={value}
                        disabled={saving}
                        onChange={(e) => void change(e.target.value as LogForwardLevel)}
                        style={{
                            padding: `${space[1]} ${space[2]}`,
                            borderRadius: radius.sm,
                            border: `1px solid ${palette.border}`,
                            background: palette.surface,
                            color: palette.textPrimary,
                            fontSize: font.size.xs,
                        }}
                    >
                        {LOG_FORWARD_LEVELS.map((l) => (
                            <option key={l} value={l}>
                                {t(`level.${l}`)}
                            </option>
                        ))}
                    </select>
                </label>
                <div style={{ color: palette.textSecondary, fontSize: font.size.xs, lineHeight: 1.5 }}>
                    {t("settings.note")}
                </div>
            </div>
        </Card>
    );
}
