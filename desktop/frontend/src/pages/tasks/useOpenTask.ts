import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";

import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import { qk } from "@/lib/queryKeys";

/** Goes to the page of a task that was just started. */
export function useOpenTask(): (task: { id: string }) => void {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const qc = useQueryClient();
    return ({ id }) => {
        void qc.invalidateQueries({ queryKey: qk.bulkTasks(project.id) });
        void navigate(taskHref(project.slug, id));
    };
}
