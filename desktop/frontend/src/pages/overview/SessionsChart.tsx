import { cn } from "@/lib/cn";
import type { SessionStats } from "@/lib/api";
import { counted } from "@/lib/nouns";
import { locale, useT } from "@/i18n";

const clock = (start: string) =>
    new Date(start).toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

// Every fourth hour has a label.
const LABEL_EVERY = 4;

// SessionsChart shows the new sessions of each hour, the current one
// highlighted: it is not over yet.
export default function SessionsChart({ hourly, total }: Pick<SessionStats, "hourly" | "total">) {
    const t = useT();
    const busiest = hourly.reduce((a, b) => (b.count > a.count ? b : a), { start: "", count: 0 });
    // Even, so that the line in the middle is a whole number.
    const max = Math.max(2, Math.ceil(busiest.count / 2) * 2);
    return (
        <div>
            <div
                role="img"
                aria-label={
                    total > 0
                        ? t("overview:sessions.chart", { hours: hourly.length, time: clock(busiest.start), count: busiest.count, total })
                        : t("overview:sessions.chartEmpty", { hours: hourly.length })
                }
                className="relative mt-5 h-38 text-xs text-text-secondary tabular-nums"
            >
                {[max, max / 2, 0].map((value, i) => (
                    <div
                        key={value}
                        className={cn("absolute right-0 left-7 border-t", value > 0 && "border-surface-hover")}
                        style={{ top: `${i * 50}%` }}
                    >
                        <span className="absolute -top-2 -left-7 w-5 text-right">{value}</span>
                    </div>
                ))}
                <div className="absolute inset-y-0 right-0 left-9 flex gap-0.5 sm:gap-1">
                    {hourly.map(({ start, count }, i) => (
                        <div
                            key={start}
                            title={`${clock(start)}${t("common:comma")}${counted(t, "session", count, count)}`}
                            className="flex flex-1 items-end"
                        >
                            <div
                                className={cn(
                                    "w-full rounded-t-sm",
                                    i === hourly.length - 1 ? "bg-text-primary" : "bg-text-muted",
                                )}
                                style={{ height: `${(count / max) * 100}%` }}
                            />
                        </div>
                    ))}
                </div>
            </div>
            <div aria-hidden className="mt-2 ml-9 flex text-xs text-text-secondary tabular-nums">
                {hourly
                    .filter((_, i) => i % LABEL_EVERY === 0)
                    .map(({ start }) => (
                        <span key={start} className="flex-1">
                            {clock(start)}
                        </span>
                    ))}
            </div>
        </div>
    );
}
