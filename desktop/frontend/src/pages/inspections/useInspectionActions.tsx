import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import { inspectionRunHref } from "@/layout/nav";
import { type Inspection, type Project, deleteInspection, runInspection } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import InspectionDialog from "./InspectionDialog";

type Open = { do: "edit"; inspection: Inspection | null } | { do: "delete"; inspection: Inspection };

/** What can be done with inspections, for the list and the page of one.
 *  dialogs belongs somewhere on the page. */
export function useInspectionActions(project: Pick<Project, "id" | "slug">, onDeleted?: () => void) {
    const client = useQueryClient();
    const navigate = useNavigate();
    const access = useAccess(project.id);
    const [open, setOpen] = useState<Open | null>(null);
    const close = () => setOpen(null);
    const reload = () => client.invalidateQueries({ queryKey: qk.inspections(project.id) });
    const run = useMutation({
        mutationFn: (id: string) => runInspection(project.id, id),
        onSuccess: (started) => navigate(inspectionRunHref(project.slug, started.id)),
        onError: (e) => toast.error(`Could not start it: ${humanizeError(e)}`),
        onSettled: reload,
    });
    const dialogs = (
        <>
            {open?.do === "edit" && (
                <InspectionDialog projectID={project.id} inspection={open.inspection} onClose={close} onSaved={reload} />
            )}
            <ConfirmDialog
                open={open?.do === "delete"}
                onOpenChange={(o) => !o && close()}
                title={`Delete “${open?.inspection?.name}”?`}
                description="Its runs and all of their results are deleted too. This cannot be undone."
                confirmLabel="Delete inspection"
                destructive
                onConfirm={async () => {
                    if (!open?.inspection) return;
                    await deleteInspection(project.id, open.inspection.id);
                    toast.success(`“${open.inspection.name}” is deleted`);
                    onDeleted?.();
                    await reload();
                }}
            />
        </>
    );
    return {
        access,
        mayRun: access.can("hosts:scan"),
        mayChange: access.can("alerts:manage"),
        run: run.mutate,
        starting: run.isPending ? run.variables : undefined,
        open: setOpen,
        dialogs,
    };
}
