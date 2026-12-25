import { useT } from "@/i18n";
import type { Display, DisplayUse } from "@/lib/api";
import { cn } from "@/lib/cn";
import { isHighUsage } from "@/lib/usage";

const WHAT = ["cpu", "memory", "disk"] as const;
type Usage = Display["usage"];

/** What any host reported. */
export const measured = (usage: Usage) => WHAT.filter((what) => usage[what].hosts > 0);

const HOSTS = 4;

/** The average of all hosts with its last hour, and below it the hosts that use
 *  the most, or how many use much where they are not named. A disk does not
 *  change within an hour: it has a bar, and no course. */
export default function UsageView({ usage, names }: { usage: Usage; names: boolean }) {
    const t = useT();
    const shown = measured(usage);
    return (
        <div className="grid h-full gap-10 px-8 py-4" style={{ gridTemplateColumns: `repeat(${shown.length}, minmax(0, 1fr))` }}>
            {shown.map((what) => (
                <section key={what} className="flex min-w-0 flex-col">
                    <h2 className="flex items-baseline justify-between border-b border-border pb-1.5 text-lg font-semibold">
                        {what === "memory" ? t("alerts:metric.memory") : t(`topology:usage.${what}`)}
                        <span className="text-xs font-normal text-text-muted">{what === "disk" ? t("bigScreen:fullest") : t("bigScreen:hour")}</span>
                    </h2>
                    <p className="flex items-baseline gap-2 pt-3 pb-2">
                        <span className="text-xl leading-8 font-semibold tabular-nums">{Math.round(usage[what].average)}%</span>
                        <span className="text-base text-text-secondary">{t("bigScreen:average")}</span>
                    </p>
                    <div className="flex h-14 flex-col justify-center">
                        {what === "disk" ? <Bar percent={usage.disk.average} /> : <Course hour={usage.hour} what={what} />}
                    </div>
                    {names ? <Most use={usage[what]} /> : <Many use={usage[what]} />}
                </section>
            ))}
        </div>
    );
}

function Most({ use }: { use: DisplayUse }) {
    return (
        <ul className="mt-3">
            {use.top.slice(0, HOSTS).map((h, i) => (
                <li key={`${h.host} ${i}`} className="flex h-13 items-center justify-between gap-3 border-t border-border">
                    <span className="truncate text-base text-text-secondary">{h.host}</span>
                    <Percent percent={h.percent} />
                </li>
            ))}
        </ul>
    );
}

const Percent = ({ percent }: { percent: number }) => (
    <span className={cn("text-lg font-semibold tabular-nums", isHighUsage(percent) && "text-warning")}>{Math.round(percent)}%</span>
);

function Many({ use }: { use: DisplayUse }) {
    const t = useT();
    const rows = [
        [80, use.over_80],
        [90, use.over_90],
    ] as const;
    return (
        <dl className="mt-3">
            {rows.map(([percent, count]) => (
                <div key={percent} className="flex h-18 items-center justify-between gap-3 border-t border-border">
                    <dt className="text-base text-text-secondary">{t("bigScreen:over", { percent })}</dt>
                    <dd className={cn("text-xl font-semibold tabular-nums", count > 0 ? "text-warning" : "text-text-muted")}>{t("bigScreen:hosts", { count })}</dd>
                </div>
            ))}
        </dl>
    );
}

function Bar({ percent }: { percent: number }) {
    return (
        <span aria-hidden className="block h-1.5 overflow-hidden rounded-pill bg-border">
            <span className={cn("block h-full rounded-pill", isHighUsage(percent) ? "bg-warning" : "bg-text-primary")} style={{ width: `${percent}%` }} />
        </span>
    );
}

const HOUR_MS = 3_600_000;

/** The last hour from 0 to 100 %, so that a line that is high is much. */
function Course({ hour, what }: { hour: Usage["hour"]; what: "cpu" | "memory" }) {
    return (
        <svg aria-hidden viewBox={`0 0 ${HOUR_MS} 100`} preserveAspectRatio="none" className="block h-full w-full border-b border-border-strong text-text-primary">
            {lines(hour, what).map((points, i) => (
                <polyline key={i} points={points} fill="none" stroke="currentColor" strokeWidth={1.25} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
            ))}
        </svg>
    );
}

/** The points of the lines, broken where nothing was recorded. */
export function lines(hour: Usage["hour"], what: "cpu" | "memory"): string[] {
    const end = hour.at(-1)?.at_ms ?? 0;
    const step = Math.min(...hour.slice(1).map((p, i) => p.at_ms - hour[i]!.at_ms));
    const out: string[][] = [];
    let last = -Infinity;
    for (const p of hour) {
        const value = p[what];
        if (value === undefined) continue;
        if (out.length === 0 || p.at_ms - last > 2.5 * step) out.push([]);
        out.at(-1)!.push(`${p.at_ms - end + HOUR_MS},${(100 - value).toFixed(1)}`);
        last = p.at_ms;
    }
    return out.map((line) => line.join(" "));
}
