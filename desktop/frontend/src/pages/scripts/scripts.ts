import type { Interpreter, Script } from "@/lib/api";
import { scheduleText } from "@/lib/schedule";
import { formatSeconds } from "@/lib/time";
import { locale, t } from "@/i18n";
import { personName } from "@/lib/personName";

// What the server allows (internal/operations/ops_scripts.go).
export const MAX_TIMEOUT_S = 3600;
export const DEFAULT_TIMEOUT_S = 300;
/** How many scheduled runs of a script the server keeps. */
export const KEPT_RUNS = 30;

export const INTERPRETERS: readonly Interpreter[] = ["bash", "sh", "python3", "powershell"];

/** "bash, up to 5m per host" */
export const howItRuns = (s: Pick<Script, "interpreter" | "timeout_sec">) =>
    t("scripts:text.how", { interpreter: s.interpreter, time: formatSeconds(s.timeout_sec) });

/** When it runs by itself, in words. */
export function whenItRuns({ schedule, new_hosts }: Script): string {
    if (!new_hosts) return scheduleText(schedule);
    return schedule ? t("scripts:newHosts.also", { schedule: scheduleText(schedule) }) : t("scripts:newHosts.only");
}

/** Who saved it last, with whose right it runs by itself. */
export const savedBy = (s: Script) => personName(t, s.updated_by_name);

export const at = (ms: number) => new Date(ms).toLocaleString(locale());
