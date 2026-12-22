import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useShell } from "@/layout/ProjectShell";
import { projectHref, taskHref } from "@/layout/nav";
import type { Project } from "@/lib/api";
import { useBulkTaskPages } from "@/lib/queries/bulkTasks";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { hostsDone } from "@/pages/tasks/tasks";

// RunningTasks is the bulk tasks of the project that have not finished, in
// the status bar: nothing while none runs, the only one with its progress,
// or how many there are. Only for who may see tasks.
export default function RunningTasks() {
    const { project } = useShell();
    return project && <Running key={project.id} project={project} />;
}

function Running({ project }: { project: Project }) {
    const operator = hasRole(useProjectRole(project.id), "operator");
    const { items, hasMore } = useBulkTaskPages(project.id, { active: true }, operator);
    const tasks = items ?? [];
    const [task] = tasks;
    if (!operator || !task) return null;
    const one = tasks.length === 1;
    return (
        <Button asChild variant="ghost" size="xs" className="font-normal text-text-secondary" data-testid="running-tasks">
            <Link to={one ? taskHref(project.slug, task.id) : projectHref(project.slug, "activity/tasks?state=running")}>
                <StatusDot size={6} tone="info" />
                {one ? "1 task" : `${tasks.length}${hasMore ? "+" : ""} tasks`}
                <span className="max-md:hidden">
                    running{one && `, ${hostsDone(task)} of ${task.hosts}`}
                </span>
            </Link>
        </Button>
    );
}
