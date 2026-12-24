import { t, word } from "@/i18n";
import type { Schedule } from "@/lib/api";

export const weekdayLabel = (day: string) => word("common:weekday", day);

/** When something runs by itself, in words. */
export function scheduleText(s?: Schedule): string {
    if (!s) return t("common:schedule.byHand");
    const when = { at: s.at, zone: s.time_zone };
    if (s.every === "day") return t("common:schedule.daily", when);
    return t("common:schedule.weekly", { ...when, weekday: weekdayLabel(s.weekday ?? "week") });
}

/** Whether nothing of a schedule is missing. */
export const scheduleComplete = (s?: Schedule) => !s || (!!s.at && !!s.time_zone.trim());
