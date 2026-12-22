import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import { type BulkTask, retryBulkTask } from "@/lib/api";
import { plural } from "@/pages/fleet/agentUpgrades";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { type HostOutcome, outcomeStates, retryChoices } from "./tasks";

// RetryDialog repeats a finished task on the hosts of the chosen outcomes,
// as a new task.
export default function RetryDialog({
    projectID,
    task,
    onClose,
    onRetried,
}: {
    projectID: string;
    task: BulkTask;
    onClose: () => void;
    onRetried: (next: BulkTask) => void;
}) {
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
            title="Retry this task"
            description="It starts a new task with the same request, on the hosts:"
            submitLabel={`Retry on ${plural(n, "host")}`}
            submitDisabled={n === 0 || (command && !countTyped(n, typed))}
            destructive={command}
            onSubmit={async () => {
                const states = outcomeStates(chosen.map((c) => c.outcome));
                onRetried(await retryBulkTask(projectID, task.id, { states }));
            }}
            data-testid="retry-dialog"
        >
            <div className="flex flex-col gap-2">
                {choices.map((c) => (
                    <div key={c.outcome}>
                        <CheckboxLabel checked={ticked.has(c.outcome)} onChange={(on) => toggle(c.outcome, on)}>
                            <span className="text-text-primary">
                                {c.label} ({c.count})
                            </span>
                        </CheckboxLabel>
                        {c.warning && <p className="pl-6 text-sm text-warning">{c.warning}</p>}
                    </div>
                ))}
            </div>
            {command && <TypedCount n={n} typed={typed} onChange={setTyped} />}
        </FormDialog>
    );
}
