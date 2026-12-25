import { useState } from "react";
import dayjs from "dayjs";

import OptionSelect from "@/components/OptionSelect";
import TimeInput from "@/components/TimeInput";
import { clockTime } from "@/lib/time";
import { useT } from "@/i18n";

const DAYS = [1, 7, 30] as const;

interface Props {
    /** When the access ends; undefined for never. */
    value: string | undefined;
    onChange: (endsAt: string | undefined) => void;
    /** The end of whoever gives the access, who can give no later one. */
    max?: string;
}

// EndField asks when the access to a project ends: never, after some days, or
// at a chosen time.
export default function EndField({ value, onChange, max }: Props) {
    const t = useT();
    const [opened] = useState(Date.now);
    const [choice, setChoice] = useState(value ? "at" : "never");
    const last = max === undefined ? undefined : dayjs(max).valueOf();
    const inDays = (n: number) => dayjs(opened).add(n, "day").valueOf();
    const set = (ms: number) => onChange(new Date(ms).toISOString());

    function choose(next: string) {
        setChoice(next);
        if (next === "never") onChange(undefined);
        else if (next === "at") set(value ? dayjs(value).valueOf() : Math.min(inDays(7), last ?? Infinity));
        else set(inDays(Number(next)));
    }

    return (
        <div className="flex flex-wrap items-center gap-2">
            <OptionSelect
                aria-label={t("common:end.label")}
                value={choice}
                onChange={choose}
                options={[
                    ...(last === undefined ? [{ value: "never", label: t("common:end.never") }] : []),
                    ...DAYS.filter((n) => last === undefined || inDays(n) <= last).map((n) => ({ value: String(n), label: t("common:end.days", { count: n }) })),
                    { value: "at", label: t("common:end.choose") },
                ]}
            />
            {choice === "at" && value && <TimeInput label={t("common:end.at")} value={dayjs(value).valueOf()} min={opened} max={last} onChange={set} />}
            {choice !== "at" && value && <span className="text-sm text-text-muted">{t("common:end.until", { time: clockTime(value) ?? "" })}</span>}
        </div>
    );
}
