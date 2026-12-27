import { type ReactNode, useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import { useT } from "@/i18n";
import { type Container, type ContainerAction, runContainerAction } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { qk } from "@/lib/queryKeys";
import { OthersAtWork } from "@/pages/host/work/later";

import { type ActingNow, actFailed, actKey, useActing } from "../shared/acting";

/** What can be done with a container now, the usual first. */
export function actionsFor(c: Container): readonly ContainerAction[] {
    if (c.runtime === "cri" || c.state === "removing" || c.state === "stopping") return [];
    return ["running", "paused", "restarting"].includes(c.state) ? ["restart", "stop"] : ["start"];
}

interface Asked {
    container: Container;
    action: "stop" | "restart";
    /** The server said that stopping it deletes it. */
    deletes?: boolean;
}

export interface ContainerActions {
    run: (container: Container, action: ContainerAction) => void;
    /** What is being done to the container with this ID. */
    acting: (id: string) => ActingNow | undefined;
    dialog: ReactNode;
}

interface Doing extends ActingNow {
    container: Container;
    action: ContainerAction;
    deletes?: boolean;
}

const DONE = { start: "started", stop: "stopped", restart: "restarted" } as const;

// useContainerActions starts a container at once, and asks before it stops
// or restarts one. The server goes on with it when the page is left.
// done gets the state it has then, "" if it is gone.
export function useContainerActions(projectID: string, hostID: string, active: boolean, done: (container: Container, state: string) => void): ContainerActions {
    const t = useT();
    const queryClient = useQueryClient();
    // The first one is asked. A second question may come while another is open.
    const [questions, setQuestions] = useState<Asked[]>([]);
    const here = useRef(false);
    useEffect(() => {
        here.current = true;
        return () => {
            here.current = false;
        };
    }, []);
    const at = [projectID, hostID, "container"] as const;
    const reload = () => void queryClient.invalidateQueries({ queryKey: qk.hostContainers(projectID, hostID) });
    const acting = useActing(at, active, reload);
    const { mutate } = useMutation({
        mutationKey: actKey(at),
        mutationFn: ({ container, action, deletes }: Doing) => runContainerAction(projectID, hostID, container.id, action, deletes),
        onSuccess: ({ state }, { container, action }) => {
            toast.success(t(`collected:containers.actions.${DONE[action]}`, { name: nameOf(container) }));
            done(container, state);
        },
        onError: (e, { container, action }) => {
            const deletes = e instanceof ApiError && e.code === "would_delete";
            if (deletes && here.current) return setQuestions((all) => [...all, { container, action: "stop", deletes }]);
            const why = deletes ? new Error(t("collected:containers.actions.wouldDelete")) : e;
            actFailed(t, `${t(`collected:containers.actions.${action}`)} ${nameOf(container)}`, why);
        },
        // Also after a failure, when the server collected them again too.
        onSettled: () => {
            reload();
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) });
        },
    });
    const run = (what: Omit<Doing, "target">) => mutate({ ...what, target: what.container.id });
    const asked = questions[0];
    return {
        run: (container, action) => {
            if (action === "start") run({ container, action });
            else setQuestions([{ container, action }]);
        },
        acting,
        dialog: asked && (
            <ConfirmDialog
                key={`${asked.container.id} ${asked.deletes}`}
                open
                onOpenChange={(open) => !open && setQuestions((all) => all.filter((q) => q !== asked))}
                title={t(`collected:containers.actions.${asked.deletes ? "delete" : asked.action}Title`, { name: nameOf(asked.container) })}
                description={<Consequence {...asked} />}
                confirmLabel={t(`collected:containers.actions.${asked.deletes ? "deleteLabel" : asked.action}`)}
                destructive
                onConfirm={() => run(asked)}
            >
                <OthersAtWork projectID={projectID} hostIDs={[hostID]} />
            </ConfirmDialog>
        ),
    };
}

export const nameOf = (c: Container) => c.name || c.id.slice(0, 12);

function Consequence({ container, action, deletes }: Asked) {
    const t = useT();
    // Only the name of the label is collected, not the unit.
    const service = container.labels?.some((l) => l.name === "PODMAN_SYSTEMD_UNIT");
    return (
        <div className="grid gap-2">
            <p>{t(`collected:containers.actions.${deletes ? "delete" : action}Text`)}</p>
            {service && <p>{t("collected:containers.actions.service")}</p>}
        </div>
    );
}
