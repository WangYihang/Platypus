import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useShell } from "@/layout/ProjectShell";
import { TASKS, projectHref, taskHref } from "@/layout/nav";
import type { Project } from "@/lib/api";
import { counted } from "@/lib/nouns";
import { hostsDone, useBulkTaskPages, waitsForPlace } from "@/lib/queries/bulkTasks";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

// RunningTasks is the bulk tasks of the project that have not finished, in
// the status bar: nothing while none runs, the only one with its progress,
// or how many there are. It says "waiting" if every one of them waits for the
// server. Only for who may see tasks.
export default function RunningTasks() {
    const { project } = useShell();
    return project && <Running key={project.id} project={project} />;
}

function Running({ project }: { project: Project }) {
    const t = useT();
    const shown = useAccess(project.id).can(...TASKS);
    const { items, hasMore } = useBulkTaskPages(project.id, { active: true }, shown);
    const tasks = items ?? [];
    const [task] = tasks;
    if (!shown || !task) return null;
    const one = tasks.length === 1;
    // Of tasks on further pages nothing is known, so they may run.
    const waiting = !hasMore && tasks.every(waitsForPlace);
    return (
        <Button asChild variant="ghost" size="xs" className="font-normal text-text-secondary" data-testid="running-tasks">
            <Link to={one ? taskHref(project.slug, task.id) : projectHref(project.slug, "activity/tasks?state=running")}>
                <StatusDot size={6} tone={waiting ? "neutral" : "info"} />
                {counted(t, "task", tasks.length, `${tasks.length}${hasMore ? "+" : ""}`)}
                <span className="max-md:hidden [&:lang(zh)]:-ml-1">
                    {waiting
                        ? t("common:tasks.waiting")
                        : one && task.hostname
                        ? t("common:tasks.runningAt", { host: task.hostname })
                        : one
                        ? t("common:tasks.runningOn", { done: hostsDone(task), of: task.hosts })
                        : t("common:tasks.running")}
                </span>
            </Link>
        </Button>
    );
}
