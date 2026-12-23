import { Badge } from "@/components/ui/badge";
import { palette, tones } from "@/layout/theme";
import type { BulkTask } from "@/lib/api";
import { cn } from "@/lib/cn";
import { counted } from "@/lib/nouns";
import { hostsDone } from "@/lib/queries/bulkTasks";

import { outcomeCounts } from "./tasks";
import { t } from "@/i18n";

// TaskProgress is a bar with a part for every outcome; what is empty has not
// started yet.
export default function TaskProgress({ task, className }: { task: BulkTask; className?: string }) {
    const done = hostsDone(task);
    return (
        <span
            role="progressbar"
            aria-label={t("tasks:hostsDone")}
            aria-valuemin={0}
            aria-valuemax={task.hosts}
            aria-valuenow={done}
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
                            background: c.tone === "neutral" ? palette.textMuted : tones[c.tone].fg,
                        }}
                    />
                ))}
        </span>
    );
}

/** How far the task is, in words. */
export function progressText(task: BulkTask): string {
    return task.state === "running"
        ? t("tasks:progress", { done: hostsDone(task), count: task.hosts })
        : counted(t, "host", task.hosts, task.hosts);
}

/** The hosts per outcome, with words, so that colour is not all there is. */
export function TaskCounts({ task }: { task: BulkTask }) {
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1" data-testid="task-counts">
            {outcomeCounts(task).map((c) => (
                <Badge key={c.outcome} tone={c.tone} dot className="font-normal tabular-nums">
                    {t(`tasks:counted.${c.outcome}`, { count: c.count })}
                </Badge>
            ))}
        </span>
    );
}
