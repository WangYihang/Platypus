import { Button } from "@/components/ui/button";
import type { Preparation } from "@/lib/api";
import { cn } from "@/lib/cn";
import type { Access } from "@/lib/permissions";
import { type T, useT } from "@/i18n";

import PrepareLine from "./PrepareLine";
import StateSign from "@/components/StateSign";
import { type Mark, bar } from "./state";
import type { Phase } from "./usePhase";
import { useRetryPreparation } from "./usePreparation";
import { failedText, lasted, stepText } from "./words";

interface Props {
    projectID: string;
    hostID: string;
    p: Preparation;
    phase: Phase;
    access: Access;
    /** Opens the log of the host. */
    onLog: () => void;
}

/** PrepareBar is how far the plugins of a host are: what works already, what
 *  is done now, and what failed. */
export default function PrepareBar({ projectID, hostID, p, phase, access, onLog }: Props) {
    const t = useT();
    const { filled, marks } = bar(p);
    const round = p.round!;
    const count = t("prepare:hostCount", { done: round.done, total: round.total });
    return (
        <section aria-label={title(t, p, phase)} className="grid max-w-286 gap-3" data-testid="prepare-bar" data-phase={phase}>
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                <h2 className="flex items-center gap-1.5 text-sm font-medium text-text-primary">
                    {phase !== "running" && <StateSign state={phase === "failed" ? "failed" : "done"} />}
                    {title(t, p, phase)}
                </h2>
                <span className="text-sm text-text-secondary tabular-nums">
                    {count}
                    {phase === "running"
                        ? p.seconds_left !== undefined && ` · ${t("prepare:left", { n: p.seconds_left })}`
                        : ` · ${t("prepare:took", { time: lasted(round.elapsed_ms) })}`}
                </span>
            </div>
            <Milestones filled={filled} marks={marks} label={title(t, p, "running")} value={count} />
            <div className="flex min-h-8 items-center justify-between gap-4">
                <p className="min-w-0 truncate text-sm text-text-secondary tabular-nums max-sm:whitespace-normal">{sentence(t, p, phase)}</p>
                <div className="flex shrink-0 gap-2">
                    {p.details && (
                        <Button size="sm" variant="outline" onClick={onLog}>
                            {t("prepare:log")}
                        </Button>
                    )}
                    {phase === "failed" && <Retry projectID={projectID} hostID={hostID} access={access} />}
                </div>
            </div>
        </section>
    );
}

function title(t: T, p: Preparation, phase: Phase): string {
    const upgrade = p.round?.kind === "upgrade";
    if (phase === "failed") return t("prepare:partly", { count: p.round?.failed ?? 0 });
    if (phase === "ready") return t(upgrade ? "prepare:upgraded" : "prepare:ready");
    return t(upgrade ? "prepare:upgrading" : "prepare:title");
}

function sentence(t: T, p: Preparation, phase: Phase): string | undefined {
    if (phase === "failed") return failedText(p.failures);
    if (phase === "ready") return p.round?.kind === "first" ? t("prepare:collecting") : undefined;
    if (!p.details) return undefined;
    return p.current ? stepText(p.current) : t("prepare:starting");
}

function Retry({ projectID, hostID, access }: Pick<Props, "projectID" | "hostID" | "access">) {
    const t = useT();
    const retry = useRetryPreparation(projectID, hostID);
    const why = access.can("plugins:manage") ? undefined : access.need("plugins:manage");
    return (
        <Button size="sm" variant="outline" disabled={!!why} title={why} loading={retry.isPending} onClick={() => retry.mutate()}>
            {t("prepare:retry")}
        </Button>
    );
}

/** The line with its marks, each with its name; where there is no room the names are a list below. */
function Milestones({ filled, marks, label, value }: { filled: number; marks: Mark[]; label: string; value: string }) {
    const t = useT();
    const name = (m: Mark) => (m.group ? t(`prepare:group.${m.group}`) : t("prepare:connected"));
    const color = (m: Mark) => (m.state === "done" || m.state === "failed" ? "text-text-primary" : "text-text-muted");
    const missing = (m: Mark) => m.state === "failed" && <span className="text-text-secondary"> · {t("prepare:missing", { count: m.failed })}</span>;
    const line = <PrepareLine percent={filled} label={label} value={value} />;
    if (marks.length === 0) return line;
    return (
        <div className="@container">
            <div className="relative py-2">
                {line}
                {marks.map((m) => (
                    <span
                        key={name(m)}
                        className="absolute top-1/2 grid h-4 -translate-y-1/2 place-items-center rounded-full bg-main px-0.5"
                        style={m.place === 100 ? { right: -2 } : { left: `calc(${m.place}% - ${m.place ? 9 : 2}px)` }}
                    >
                        <StateSign state={m.state} />
                    </span>
                ))}
            </div>
            <ul className="relative mt-1 h-4 text-xs @max-lg:mt-1.5 @max-lg:flex @max-lg:h-auto @max-lg:flex-wrap @max-lg:gap-x-4 @max-lg:gap-y-1.5">
                {marks.map((m) => (
                    <li
                        key={name(m)}
                        data-state={m.state}
                        className={cn(
                            "flex items-center gap-1.5 whitespace-nowrap transition-colors duration-500 @lg:absolute @lg:block",
                            color(m),
                            m.place > 0 && m.place < 100 && "@lg:-translate-x-1/2",
                        )}
                        style={m.place === 100 ? { right: 0 } : { left: `${m.place}%` }}
                    >
                        <StateSign state={m.state} className="@lg:hidden" />
                        {name(m)}
                        {missing(m)}
                    </li>
                ))}
            </ul>
        </div>
    );
}
