import { useEffect, useRef } from "react";
import { toast } from "sonner";

import { useOpenTask } from "@/pages/tasks/useOpenTask";

import { explainInstallError } from "./installErrors";

/** What a dialog does with the task that it started: it closes and goes to the task,
 *  unless somebody has closed it before. refused then says why there is no task. */
export function useStartedTask(open: boolean, onClose: () => void) {
    const openTask = useOpenTask();
    const here = useRef(open);
    useEffect(() => {
        here.current = open;
        return () => void (here.current = false);
    }, [open]);
    return {
        started: (task: { id: string }) => {
            if (!here.current) return;
            onClose();
            openTask(task);
        },
        /** True when nobody looks at the dialog any more. */
        refused: (err: unknown) => {
            if (!here.current) toast.error(explainInstallError(err));
            return !here.current;
        },
    };
}

export type StartedTask = ReturnType<typeof useStartedTask>;
