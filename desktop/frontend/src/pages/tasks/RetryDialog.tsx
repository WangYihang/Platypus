import { useState } from "react";

import { useQueryClient } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import { type BulkTask, retryBulkTask } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { type HostOutcome, outcomeStates, retryChoices } from "./tasks";
import { useT } from "@/i18n";

// RetryDialog repeats a finished task on the hosts of the chosen outcomes,
// as a new task.
export default function RetryDialog({
    projectID,
    task,
    left,
    onClose,
    onRetried,
}: {
    projectID: string;
    task: BulkTask;
    /** How many files and folders are left of a removal, on its one host. */
    left?: number;
    onClose: () => void;
    onRetried: (next: BulkTask) => void;
}) {
    const t = useT();
    const qc = useQueryClient();
    const choices = retryChoices(task);
    const [ticked, setTicked] = useState(() => new Set(choices.filter((c) => c.ticked).map((c) => c.outcome)));
    const [typed, setTyped] = useState("");
    const chosen = choices.filter((c) => ticked.has(c.outcome));
    const n = chosen.reduce((sum, c) => sum + c.count, 0);
    const command = task.kind === "exec";
    const toggle = (outcome: HostOutcome, on: boolean) => {
        const next = new Set(ticked);
        if (on) next.add(outcome);
        else next.delete(outcome);
        setTicked(next);
    };
    return (
        <FormDialog
            open
            onOpenChange={(o) => !o && onClose()}
            title={t("tasks:retry.title")}
            description={left ? t("tasks:retry.remaining", { count: left }) : t("tasks:retry.description")}
            submitLabel={left ? t("common:actions.retry") : t("tasks:retry.submit", { count: n })}
            submitDisabled={n === 0 || (command && !countTyped(n, typed))}
            destructive={command}
            onSubmit={async (here) => {
                const states = outcomeStates(chosen.map((c) => c.outcome), task);
                const next = await retryBulkTask(projectID, task.id, { states })
                    // Also when it is refused: somebody else may have retried it.
                    .finally(() => void qc.invalidateQueries({ queryKey: qk.bulkTask(projectID, task.id) }));
                if (here()) onRetried(next);
            }}
            data-testid="retry-dialog"
        >
            {!left && (
                <div className="flex flex-col gap-2">
                    {choices.map((c) => (
                        <div key={c.outcome}>
                            <CheckboxLabel checked={ticked.has(c.outcome)} onChange={(on) => toggle(c.outcome, on)}>
                                <span className="text-text-primary">
                                    {t("tasks:retry.choice", { hosts: c.label, n: c.count })}
                                </span>
                            </CheckboxLabel>
                            {c.warning && <p className="pl-6 text-sm text-warning">{c.warning}</p>}
                        </div>
                    ))}
                </div>
            )}
            {command && <TypedCount n={n} typed={typed} onChange={setTyped} />}
        </FormDialog>
    );
}
