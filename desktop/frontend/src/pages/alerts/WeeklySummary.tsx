import CheckboxLabel from "@/components/CheckboxLabel";
import { ScheduleTime } from "@/components/ScheduleFields";
import type { ChannelSchedule } from "@/lib/api";
import { useT } from "@/i18n";

const SUGGESTED: ChannelSchedule = { every: "week", weekday: "monday", at: "09:00" };

/** WeeklySummary has a channel told once a week what the project needs. */
export default function WeeklySummary({
    schedule,
    onChange,
    report,
    onReport,
    canReport,
}: {
    schedule?: ChannelSchedule;
    onChange: (s?: ChannelSchedule) => void;
    report: boolean;
    onReport: (on: boolean) => void;
    /** The kind sends files. */
    canReport: boolean;
}) {
    const t = useT();
    // The report is suggested together with the summary.
    const turn = (on: boolean) => {
        onChange(on ? SUGGESTED : undefined);
        onReport(on);
    };
    return (
        <div className="grid gap-2">
            <CheckboxLabel checked={!!schedule} onChange={turn}>
                {t("alerts:channel.weeklySummary")}
            </CheckboxLabel>
            {schedule && (
                <div className="grid gap-4 sm:grid-cols-2">
                    <ScheduleTime schedule={schedule} onChange={onChange} />
                </div>
            )}
            <p className="text-xs text-text-muted">{t("alerts:channel.weeklySummaryHint")}</p>
            {schedule && canReport && (
                <div className="grid gap-1">
                    <CheckboxLabel checked={report} onChange={onReport}>
                        {t("alerts:setting.weeklyReport")}
                    </CheckboxLabel>
                    <p className="text-xs text-text-muted">{t("alerts:hint.weeklyReport")}</p>
                </div>
            )}
        </div>
    );
}
