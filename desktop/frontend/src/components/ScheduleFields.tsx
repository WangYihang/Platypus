import { useId } from "react";

import Field from "@/components/Field";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import { type Schedule, WEEKDAYS } from "@/lib/api";
import { weekdayLabel } from "@/lib/schedule";
import { type T, useT } from "@/i18n";

const everyOptions = (t: T) => [
    { value: "", label: t("common:schedule.onlyByHand") },
    { value: "day", label: t("common:schedule.everyDay") },
    { value: "week", label: t("common:schedule.everyWeek") },
];

export const ownZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

/** ScheduleFields choose when something runs by itself, or that it does not. */
export default function ScheduleFields({
    schedule,
    had,
    onChange,
}: {
    schedule?: Schedule;
    /** It has one now, which is lost without a new one. */
    had: boolean;
    onChange: (s?: Schedule) => void;
}) {
    const t = useT();
    const choose = (every: string) => {
        if (every !== "day" && every !== "week") return onChange(undefined);
        const { at = "03:00", time_zone = ownZone(), weekday = "monday" } = schedule ?? {};
        onChange({ every, at, time_zone, ...(every === "week" && { weekday }) });
    };
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("common:schedule.runIt")} hint={had && !schedule ? t("common:schedule.scheduleLost") : undefined}>
                <OptionSelect aria-label={t("common:schedule.runIt")} value={schedule?.every ?? ""} onChange={choose} options={everyOptions(t)} />
            </Field>
            {schedule && (
                <>
                    <ScheduleTime schedule={schedule} onChange={onChange} />
                    <ZoneField value={schedule.time_zone} onChange={(time_zone) => onChange({ ...schedule, time_zone })} />
                </>
            )}
        </div>
    );
}

/** ScheduleTime has the weekday and the time of a schedule. */
export function ScheduleTime<S extends Omit<Schedule, "time_zone">>({ schedule, onChange }: { schedule: S; onChange: (s: S) => void }) {
    const t = useT();
    return (
        <>
            {schedule.every === "week" && (
                <Field label={t("common:schedule.on")}>
                    <OptionSelect
                        aria-label={t("common:schedule.on")}
                        value={schedule.weekday ?? ""}
                        onChange={(d) => onChange({ ...schedule, weekday: d as Schedule["weekday"] })}
                        options={WEEKDAYS.map((d) => ({ value: d, label: weekdayLabel(d) }))}
                    />
                </Field>
            )}
            <Field label={t("common:schedule.at")} required>
                <Input type="time" required value={schedule.at} onChange={(e) => onChange({ ...schedule, at: e.target.value })} />
            </Field>
        </>
    );
}

export function ZoneField({ value, hint, onChange }: { value: string; hint?: string; onChange: (zone: string) => void }) {
    const t = useT();
    const zones = useId();
    return (
        <>
            <Field label={t("common:schedule.zone")} hint={hint} required>
                <Input list={zones} required value={value} onChange={(e) => onChange(e.target.value)} />
            </Field>
            <datalist id={zones}>{Intl.supportedValuesOf("timeZone").map((z) => <option key={z} value={z} />)}</datalist>
        </>
    );
}
