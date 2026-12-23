import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { BULK_EXEC_DEFAULT_TIMEOUT_S, BULK_EXEC_MAX_TIMEOUT_S, startBulkExec } from "@/lib/api";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { commandFromLine } from "./bulkTargets";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// BulkExecDialog runs one command on many hosts (#502).
export default function BulkExecDialog(props: BulkDialogProps) {
    const t = useT();
    const [line, setLine] = useState("");
    const [shell, setShell] = useState(true);
    const [timeoutS, setTimeoutS] = useState(String(BULK_EXEC_DEFAULT_TIMEOUT_S));
    const timeout = Number(timeoutS);
    const timeoutOK = Number.isInteger(timeout) && timeout >= 1 && timeout <= BULK_EXEC_MAX_TIMEOUT_S;
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.exec.title", { count })}
            submit={(count) => t("hosts:bulk.exec.submit", { count })}
            description={props.selector && t("hosts:bulk.exec.which")}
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
                <Label htmlFor="bulk-exec-command">{t("hosts:bulk.exec.command")}</Label>
                <Input
                    id="bulk-exec-command"
                    className="font-mono"
                    // i18n-ignore: shell commands
                    placeholder={shell ? "uptime && df -h /" : "uptime"}
                    value={line}
                    onChange={(e) => setLine(e.target.value)}
                    autoFocus
                />
                <CheckboxLabel checked={shell} onChange={setShell}>
                    <span>
                        <Trans k="hosts:bulk.exec.shell" parts={{ code: <span className="font-mono" /> }} />
                    </span>
                </CheckboxLabel>
            </div>
            <div className="flex items-center gap-2">
                <Label htmlFor="bulk-exec-timeout">{t("hosts:bulk.exec.timeout")}</Label>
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
                    {t("hosts:bulk.exec.timeoutHint", { max: BULK_EXEC_MAX_TIMEOUT_S })}
                </span>
            </div>
        </BulkStartDialog>
    );
}
