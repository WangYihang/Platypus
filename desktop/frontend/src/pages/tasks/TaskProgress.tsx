import { Badge } from "@/components/ui/badge";
import { palette, tones } from "@/layout/theme";
import type { BulkTask } from "@/lib/api";
import { cn } from "@/lib/cn";
import { counted } from "@/lib/nouns";
import { hostsDone } from "@/lib/queries/bulkTasks";

import { outcomeCounts } from "./tasks";
import { t } from "@/i18n";

// TaskProgress is a bar with a part for every outcome; what is empty has not
// started yet. The running part is pale but for what is done of it (0 to 1), and
// so is a single host that was cancelled halfway.
export default function TaskProgress({ task, part: ofHosts = 0, className }: { task: BulkTask; part?: number; className?: string }) {
    const part = task.percent === undefined ? ofHosts : task.percent / 100;
    const stopped = !!task.counts.cancelled && task.percent !== undefined;
    const done = hostsDone(task);
    return (
        <span
            role="progressbar"
            aria-label={t("tasks:hostsDone")}
            aria-valuemin={0}
            aria-valuemax={task.hosts}
            aria-valuenow={stopped ? part : done + part * (task.counts.running ?? 0)}
            className={cn("flex h-1.5 overflow-hidden rounded-pill bg-border", className)}
        >
            {outcomeCounts(task)
                .filter((c) => c.outcome !== "queued")
                .map((c) => (
                    <span
                        key={c.outcome}
                        className="transition-[width]"
                        style={{
                            width: `${(c.count / task.hosts) * 100}%`,
                            background: c.outcome === "running" ? tones.info.bg : stopped ? undefined : c.tone === "neutral" ? palette.textMuted : tones[c.tone].fg,
                        }}
                    >
                        {(c.outcome === "running" || stopped) && (
                            <span className="block h-full transition-[width]" style={{ width: `${part * 100}%`, background: stopped ? palette.textMuted : tones.info.fg }} />
                        )}
                    </span>
                ))}
        </span>
    );
}

/** How far the task is, in words. TaskCounts names a single host. */
export function progressText(task: BulkTask): string {
    if (task.items) return t("tasks:removed.items", { ...task.items });
    if (task.hostname) return task.percent === undefined ? "" : `${task.percent}%`;
    return task.state === "running"
        ? t("tasks:progress", { done: hostsDone(task), count: task.hosts })
        : counted(t, "host", task.hosts, task.hosts);
}

/** The hosts per outcome, or the only host and its outcome, with words, so that colour is not all there is. */
export function TaskCounts({ task }: { task: BulkTask }) {
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1" data-testid="task-counts">
            {outcomeCounts(task).map((c) => (
                <Badge key={c.outcome} tone={c.tone} dot className="font-normal tabular-nums">
                    {task.hostname ? `${task.hostname}${t("common:colon")}${c.label}` : t(`tasks:counted.${c.outcome}`, { count: c.count })}
                </Badge>
            ))}
        </span>
    );
}
