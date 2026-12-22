import { type ReactNode, useMemo, useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import FormDialog from "@/components/FormDialog";
import { type Host, MAX_BULK_AGENTS } from "@/lib/api";
import { explainInstallError } from "@/pages/host/plugins/installErrors";
import { useOpenTask } from "@/pages/tasks/useOpenTask";

import { plural } from "../agentUpgrades";
import BulkTargetList from "./BulkTargetList";
import TypedCount, { countTyped } from "./TypedCount";
import { targetsFromHosts } from "./bulkTargets";

/** What a bulk action's dialog is opened with. */
export interface BulkDialogProps {
    projectID: string;
    /** The hosts to choose from, as listed when the dialog opened. */
    hosts: readonly Host[];
    /** How they were chosen, such as "tag:env=prod". */
    selector: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

interface Props extends BulkDialogProps {
    /** "Run command": the title and the button add the number of hosts. */
    verb: string;
    description?: ReactNode;
    disabled?: boolean;
    // Asked before it starts: the number of hosts, typed in when there is
    // more than one, or a question in a dialog of its own.
    confirm: "count" | { label: string; description: ReactNode };
    start: (agentIDs: string[]) => Promise<{ id: string }>;
    extraActions?: ReactNode;
    children?: ReactNode;
    "data-testid": string;
}

// BulkStartDialog starts a bulk task: which of the hosts, what the action
// needs to know (children), a confirmation. The task's page takes over from
// there.
export default function BulkStartDialog({
    hosts,
    selector,
    open,
    onOpenChange,
    verb,
    description,
    disabled = false,
    confirm,
    start,
    extraActions,
    children,
    "data-testid": testID,
}: Props) {
    const openTask = useOpenTask();
    const [selected, setSelected] = useState(() => new Set(hosts.filter((h) => h.agent_id).map((h) => h.id)));
    const [typed, setTyped] = useState("");
    const [asking, setAsking] = useState(false);
    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const tooMany = n - MAX_BULK_AGENTS;
    const byCount = confirm === "count";

    async function go() {
        const task = await start(agentIDs).catch((e: unknown) => {
            throw new Error(explainInstallError(e));
        });
        onOpenChange(false);
        openTask(task);
    }

    return (
        <>
            <FormDialog
                open={open}
                onOpenChange={onOpenChange}
                title={`${verb} on ${plural(n, "host")}`}
                description={
                    <>
                        {selector && (
                            <>
                                Hosts matching <span className="font-mono">{selector}</span>, as listed when this opened.{" "}
                            </>
                        )}
                        {description}
                    </>
                }
                submitLabel={`${verb.split(" ", 1)[0]} on ${plural(n, "host")}${byCount ? "" : "…"}`}
                submitDisabled={disabled || n === 0 || tooMany > 0 || (byCount && !countTyped(n, typed))}
                destructive={byCount}
                wide
                onSubmit={byCount ? go : () => setAsking(true)}
                extraActions={extraActions}
                data-testid={testID}
            >
                {children}
                <BulkTargetList hosts={hosts} selected={selected} onChange={setSelected} />
                {tooMany > 0 && (
                    <p className="text-sm text-danger">
                        At most {MAX_BULK_AGENTS} hosts at once; untick {tooMany}.
                    </p>
                )}
                {byCount && <TypedCount n={n} typed={typed} onChange={setTyped} />}
            </FormDialog>
            {!byCount && (
                <ConfirmDialog
                    open={asking}
                    onOpenChange={setAsking}
                    title={`${verb} on ${plural(n, "host")}?`}
                    description={confirm.description}
                    confirmLabel={confirm.label}
                    onConfirm={go}
                />
            )}
        </>
    );
}
