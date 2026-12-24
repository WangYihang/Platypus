import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { BULK_EXEC_DEFAULT_TIMEOUT_S, BULK_EXEC_MAX_TIMEOUT_S, type Script, runScript, startBulkExec } from "@/lib/api";
import { useScript, useScripts } from "@/lib/queries/scripts";
import { formatSeconds } from "@/lib/time";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { commandFromLine } from "./bulkTargets";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// BulkExecDialog runs one command, or a saved script, on many hosts (#502).
export default function BulkExecDialog(props: BulkDialogProps) {
    const t = useT();
    const [line, setLine] = useState("");
    const [shell, setShell] = useState(true);
    const [timeoutS, setTimeoutS] = useState(String(BULK_EXEC_DEFAULT_TIMEOUT_S));
    const { data: scripts = [] } = useScripts(props.projectID);
    const [scriptID, setScriptID] = useState("");
    const { data: script, error } = useScript(props.projectID, scriptID, !!scriptID);
    const timeout = Number(timeoutS);
    const timeoutOK = Number.isInteger(timeout) && timeout >= 1 && timeout <= BULK_EXEC_MAX_TIMEOUT_S;
    const command = (
        <>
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
        </>
    );
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.exec.title", { count })}
            submit={(count) => t("hosts:bulk.exec.submit", { count })}
            description={props.selector && t("hosts:bulk.exec.which")}
            disabled={scriptID ? !script || script.unreadable : !line.trim() || !timeoutOK}
            confirm="count"
            start={(agentIDs) =>
                script && scriptID
                    ? runScript(props.projectID, script, agentIDs)
                    : startBulkExec(props.projectID, {
                          agent_ids: agentIDs,
                          ...commandFromLine(line, shell),
                          timeout_ms: timeout * 1000,
                          selector: props.selector || undefined,
                      })
            }
            data-testid="bulk-exec-dialog"
        >
            {scripts.length > 0 && (
                <Field label={t("hosts:bulk.exec.what")}>
                    <OptionSelect
                        aria-label={t("hosts:bulk.exec.what")}
                        value={scriptID}
                        onChange={setScriptID}
                        options={[
                            { value: "", label: t("hosts:bulk.exec.typed") },
                            ...scripts.map((s) => ({ value: s.id, label: t("hosts:bulk.exec.saved", { name: s.name }) })),
                        ]}
                    />
                </Field>
            )}
            {scriptID ? <Saved script={script} error={error} /> : command}
        </BulkStartDialog>
    );
}

/** The text that will run. */
function Saved({ script, error }: { script?: Script; error: unknown }) {
    const t = useT();
    if (!script) return <InlineError error={error} />;
    return (
        <div className="grid gap-1.5">
            <pre className="max-h-48 overflow-auto rounded-md border border-border bg-rail p-2 font-mono text-xs whitespace-pre-wrap">{script.text}</pre>
            <p className="text-xs text-text-muted">
                {t("hosts:bulk.exec.savedNote", { interpreter: script.interpreter, time: formatSeconds(script.timeout_sec) })}
            </p>
        </div>
    );
}
