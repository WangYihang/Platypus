import { TriangleAlert, Unplug } from "lucide-react";
import type { ReactNode } from "react";

import StatusDot from "@/components/StatusDot";
import { locale, useT } from "@/i18n";
import { markColor } from "@/layout/theme";
import type { Display } from "@/lib/api";
import { cn } from "@/lib/cn";
import { severityTone, worstSeverity } from "@/lib/severity";

interface Props {
    display: Display;
    now: Date;
    /** When the last answer came, if none has come for a while. */
    lostSince?: Date;
}

const clock = (at: Date) => at.toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

/** What is always there: which project, how it is, the time, and whether all
 *  this is still true. */
export default function Header({ display: { project, hosts, online, alerts }, now, lostSince }: Props) {
    const t = useT();
    const offline = hosts - online;
    const worst = markColor(severityTone(worstSeverity(alerts.by_severity) ?? "info"));
    return (
        <header className="shrink-0 border-b border-border">
            {lostSince && (
                <div role="alert" className="flex items-center gap-3 bg-danger-solid px-8 py-2 text-lg font-semibold text-on-solid">
                    <Unplug aria-hidden className="size-6 shrink-0" />
                    {t("bigScreen:lost", { time: clock(lostSince) })}
                    <span className="ml-auto text-base font-medium">{t("bigScreen:lostNote")}</span>
                </div>
            )}
            <div className="flex h-17 items-center gap-8 px-8">
                <h1 className="min-w-0 flex-1 truncate text-lg font-semibold tracking-tight">{project}</h1>
                <div className={cn("flex items-center gap-8", lostSince && "opacity-35 grayscale")}>
                    <Count n={online} label={t("bigScreen:online")} mark={online > 0 && <StatusDot tone="success" size={10} />} />
                    <Count n={offline} label={t("bigScreen:offline")} mark={offline > 0 && <StatusDot tone="neutral" size={10} />} />
                    <Count
                        n={alerts.open}
                        label={t("bigScreen:alerts")}
                        mark={alerts.open > 0 && <TriangleAlert aria-hidden className="size-4.5" style={{ color: worst }} />}
                    />
                </div>
                <div className="border-l border-border pl-8 text-right tabular-nums">
                    <div className="text-xl leading-7 font-semibold">{clock(now)}</div>
                    <div className="text-xs text-text-secondary">{now.toLocaleDateString(locale("en-GB"), { month: "long", day: "numeric", weekday: "short" })}</div>
                </div>
            </div>
        </header>
    );
}

/** A number, quiet if it is one that should be none and is. */
function Count({ n, label, mark }: { n: number; label: string; mark: ReactNode }) {
    return (
        <div className="flex items-baseline gap-2">
            <span className="self-center">{mark}</span>
            <span className={cn("text-xl font-semibold tabular-nums", n === 0 && "text-text-muted")}>{n}</span>
            <span className="text-base text-text-secondary">{label}</span>
        </div>
    );
}
