import dayjs from "dayjs";

import Choices from "@/components/Choices";
import TimeInput from "@/components/TimeInput";
import { t, useT } from "@/i18n";

const HOUR = 3_600_000;

/** How long a mute may be, and how far ahead it may begin. */
export const MOST = 30 * 24 * HOUR;

/** The hours to choose from. */
const LENGTHS = ["1", "2", "8", "24"] as const;

/** A number of hours, or "at" for a time that is chosen. */
export interface Length {
    hours: (typeof LENGTHS)[number] | "at";
    at: number;
}

export const lengthLabel = (hours: string) => (hours === "24" ? t("alerts:mute.day") : t("alerts:mute.hours", { count: Number(hours) }));

/** When it ends if it begins at from. */
export const endOf = ({ hours, at }: Length, from: number) => (hours === "at" ? at : from + Number(hours) * HOUR);

/** The next full hour, at which most maintenance begins. */
export const nextHour = () => dayjs().add(1, "hour").startOf("hour").valueOf();

// LengthField asks how long: some hours from a moment, or until a chosen time.
export function LengthField({ value, from, max, hint, onChange }: { value: Length; from: number; max: number; hint: string; onChange: (value: Length) => void }) {
    const t = useT();
    return (
        <Choices
            label={t("alerts:mute.howLong")}
            value={value.hours}
            onChange={(hours) => onChange({ hours, at: endOf(value, from) })}
            options={[...LENGTHS.map((h) => ({ value: h, label: lengthLabel(h) })), { value: "at" as const, label: t("alerts:mute.chooseEnd") }]}
            hint={hint}
        >
            {value.hours === "at" && (
                <TimeInput label={t("alerts:mute.endAt")} value={value.at} min={from} max={max} onChange={(at) => onChange({ hours: "at", at })} />
            )}
        </Choices>
    );
}
