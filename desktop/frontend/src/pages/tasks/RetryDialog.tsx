import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import { type BulkTask, retryBulkTask } from "@/lib/api";
import { plural } from "@/pages/fleet/agentUpgrades";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { retryChoices } from "./tasks";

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
    const [ticked, setTicked] = useState(() => new Set(choices.filter((c) => c.ticked).map((c) => c.state)));
    const [typed, setTyped] = useState("");
    const chosen = choices.filter((c) => ticked.has(c.state));
    const n = chosen.reduce((sum, c) => sum + c.count, 0);
    const command = task.kind === "exec";
    const toggle = (state: (typeof choices)[number]["state"], on: boolean) => {
        const next = new Set(ticked);
        if (on) next.add(state);
        else next.delete(state);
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
            onSubmit={async () => onRetried(await retryBulkTask(projectID, task.id, { states: chosen.map((c) => c.state) }))}
            data-testid="retry-dialog"
        >
            <div className="flex flex-col gap-2">
                {choices.map((c) => (
                    <div key={c.state}>
                        <CheckboxLabel checked={ticked.has(c.state)} onChange={(on) => toggle(c.state, on)}>
                            <span className="text-text-primary">
                                {c.label} ({c.count})
                            </span>
                        </CheckboxLabel>
                        {c.warning && (
                            <p className={`pl-6 text-sm ${c.state === "unknown" ? "text-warning" : "text-text-secondary"}`}>
                                {c.warning}
                            </p>
                        )}
                    </div>
                ))}
            </div>
            {command && <TypedCount n={n} typed={typed} onChange={setTyped} />}
        </FormDialog>
    );
}
