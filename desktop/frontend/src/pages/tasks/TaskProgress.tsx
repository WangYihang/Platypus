import { Badge } from "@/components/ui/badge";
import { palette, tones } from "@/layout/theme";
import type { BulkTask } from "@/lib/api";
import { cn } from "@/lib/cn";
import { plural } from "@/pages/fleet/agentUpgrades";

import { hostsDone, stateCounts } from "./tasks";

// TaskProgress is a bar with a part for every state; what is empty has not
// started yet.
export default function TaskProgress({ task, className }: { task: BulkTask; className?: string }) {
    const done = hostsDone(task);
    return (
        <span
            role="progressbar"
            aria-label="Hosts done"
            aria-valuemin={0}
            aria-valuemax={task.hosts}
            aria-valuenow={done}
            className={cn("flex h-1.5 overflow-hidden rounded-pill bg-border", className)}
        >
            {stateCounts(task)
                .filter((c) => c.state !== "queued")
                .map((c) => (
                    <span
                        key={c.state}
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
export function progressText(t: BulkTask): string {
    return t.state === "running" ? `${hostsDone(t)} of ${plural(t.hosts, "host")}` : plural(t.hosts, "host");
}

/** The hosts per state, with words, so that colour is not all there is. */
export function TaskCounts({ task }: { task: BulkTask }) {
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1" data-testid="task-counts">
            {stateCounts(task).map((c) => (
                <Badge key={c.state} tone={c.tone} dot className="font-normal tabular-nums">
                    {c.count} {c.label.toLowerCase()}
                </Badge>
            ))}
        </span>
    );
}
