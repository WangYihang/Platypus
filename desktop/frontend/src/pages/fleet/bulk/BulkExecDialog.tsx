import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { BULK_EXEC_DEFAULT_TIMEOUT_S, BULK_EXEC_MAX_TIMEOUT_S, startBulkExec } from "@/lib/api";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { commandFromLine } from "./bulkTargets";

// BulkExecDialog runs one command on many hosts (#502).
export default function BulkExecDialog(props: BulkDialogProps) {
    const [line, setLine] = useState("");
    const [shell, setShell] = useState(true);
    const [timeoutS, setTimeoutS] = useState(String(BULK_EXEC_DEFAULT_TIMEOUT_S));
    const timeout = Number(timeoutS);
    const timeoutOK = Number.isInteger(timeout) && timeout >= 1 && timeout <= BULK_EXEC_MAX_TIMEOUT_S;
    return (
        <BulkStartDialog
            {...props}
            verb="Run command"
            description={props.selector && "The command goes to the hosts ticked below, not to whatever the tags match later."}
            disabled={!line.trim() || !timeoutOK}
            confirm="count"
            start={(agentIDs) =>
                startBulkExec(props.projectID, {
                    agent_ids: agentIDs,
                    ...commandFromLine(line, shell),
                    timeout_ms: timeout * 1000,
                    selector: props.selector || undefined,
                })
            }
            data-testid="bulk-exec-dialog"
        >
            <div className="flex flex-col gap-1.5">
                <Label htmlFor="bulk-exec-command">Command</Label>
                <Input
                    id="bulk-exec-command"
                    className="font-mono"
                    placeholder={shell ? "uptime && df -h /" : "uptime"}
                    value={line}
                    onChange={(e) => setLine(e.target.value)}
                    autoFocus
                />
                <CheckboxLabel checked={shell} onChange={setShell}>
                    <span>
                        Run through <span className="font-mono">sh -c</span> (Unix hosts). Untick to run the program
                        directly, arguments split on spaces.
                    </span>
                </CheckboxLabel>
            </div>
            <div className="flex items-center gap-2">
                <Label htmlFor="bulk-exec-timeout">Timeout</Label>
                <Input
                    id="bulk-exec-timeout"
                    type="number"
                    min={1}
                    max={BULK_EXEC_MAX_TIMEOUT_S}
                    className="w-24 shrink-0"
                    value={timeoutS}
                    onChange={(e) => setTimeoutS(e.target.value)}
                    aria-invalid={!timeoutOK}
                />
                <span className="text-sm text-text-secondary">
                    seconds per host (1 to {BULK_EXEC_MAX_TIMEOUT_S}). Output is kept up to 16 KiB per stream.
                </span>
            </div>
        </BulkStartDialog>
    );
}
