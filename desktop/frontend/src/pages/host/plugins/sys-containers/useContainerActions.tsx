import { type ReactNode, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import { useT } from "@/i18n";
import { type Container, type ContainerAction, runContainerAction } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { OthersAtWork } from "@/pages/host/work/later";
import type { StillHere } from "@/components/useAction";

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
    /** The container that is being started. */
    starting?: string;
    dialog: ReactNode;
}

const DONE = { start: "started", stop: "stopped", restart: "restarted" } as const;

// useContainerActions starts a container at once, and asks before it stops
// or restarts one. done gets the state it has then, "" if it is gone.
export function useContainerActions(projectID: string, hostID: string, done: (container: Container, state: string) => void): ContainerActions {
    const t = useT();
    const queryClient = useQueryClient();
    const [asked, setAsked] = useState<Asked | null>(null);
    const { mutate, mutateAsync, isPending, variables } = useMutation({
        mutationFn: ({ container, action, deletes }: { container: Container; action: ContainerAction; deletes?: boolean }) =>
            runContainerAction(projectID, hostID, container.id, action, deletes),
        onSuccess: ({ state }, { container, action }) => {
            toast.success(t(`collected:containers.actions.${DONE[action]}`, { name: nameOf(container) }));
            done(container, state);
        },
        // Also after a failure, when the server collected them again too.
        onSettled: () => {
            void queryClient.invalidateQueries({ queryKey: qk.hostContainers(projectID, hostID) });
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) });
        },
    });
    const confirm = async (ask: Asked, here: StillHere) => {
        try {
            await mutateAsync(ask);
        } catch (e) {
            if (!(e instanceof ApiError && e.code === "would_delete" && here())) throw e;
            setAsked({ ...ask, deletes: true });
        }
    };
    return {
        run: (container, action) => {
            if (action === "start") mutate({ container, action }, { onError: (e) => toast.error(humanizeError(e)) });
            else setAsked({ container, action });
        },
        starting: isPending && variables.action === "start" ? variables.container.id : undefined,
        dialog: asked && (
            <ConfirmDialog
                open
                // Not when the second question took the place of this one.
                onOpenChange={(open) => !open && setAsked((now) => (now === asked ? null : now))}
                title={t(`collected:containers.actions.${asked.deletes ? "delete" : asked.action}Title`, { name: nameOf(asked.container) })}
                description={<Consequence {...asked} />}
                confirmLabel={t(`collected:containers.actions.${asked.deletes ? "deleteLabel" : asked.action}`)}
                destructive
                onConfirm={(here) => confirm(asked, here)}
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
