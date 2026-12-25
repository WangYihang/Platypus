import CheckboxLabel from "@/components/CheckboxLabel";
import { ScheduleTime, ownZone } from "@/components/ScheduleFields";
import type { Schedule } from "@/lib/api";
import { useT } from "@/i18n";

const suggested = (): Schedule => ({ every: "week", weekday: "monday", at: "09:00", time_zone: ownZone() });

/** WeeklySummary has a channel told once a week what the project needs. */
export default function WeeklySummary({ schedule, onChange }: { schedule?: Schedule; onChange: (s?: Schedule) => void }) {
    const t = useT();
    return (
        <div className="grid gap-2">
            <CheckboxLabel checked={!!schedule} onChange={(on) => onChange(on ? suggested() : undefined)}>
                {t("alerts:channel.weeklySummary")}
            </CheckboxLabel>
            {schedule && (
                <div className="grid gap-4 sm:grid-cols-3">
                    <ScheduleTime schedule={schedule} onChange={onChange} />
                </div>
            )}
            <p className="text-xs text-text-muted">{t("alerts:channel.weeklySummaryHint")}</p>
        </div>
    );
}
