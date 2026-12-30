import { type ReactNode, useMemo, useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import FormDialog from "@/components/FormDialog";
import { type Host, MAX_BULK_AGENTS } from "@/lib/api";
import { explainInstallError } from "@/pages/host/plugins/installErrors";
import { OthersAtWork } from "@/pages/host/work/later";
import { useOpenTask } from "@/pages/tasks/useOpenTask";

import BulkTargetList from "./BulkTargetList";
import TypedCount, { countTyped } from "./TypedCount";
import { targetsFromHosts } from "./bulkTargets";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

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
    /** "Run command on 3 hosts" */
    title: (count: number) => string;
    /** The button: "Run on 3 hosts" */
    submit: (count: number) => string;
    description?: ReactNode;
    disabled?: boolean;
    // Asked before it starts: the number of hosts, typed in when there is
    // more than one, or a question in a dialog of its own. Nothing for an
    // action that changes nothing.
    // With disturbs it says who works on the hosts.
    confirm?: "count" | { title: (count: number) => string; label: string; description: ReactNode; disturbs?: boolean };
    /** Red, as for what cannot be undone. */
    destructive?: boolean;
    /** Why a host cannot take part, if so. */
    unfit?: (host: Host) => string | undefined;
    /** Why a look-only host cannot, if that is not plain: it refuses all that acts. False if the action is one that it takes. */
    lookOnly?: string | false;
    /** What is said of a host in the list, instead of its agent's version and its tags. */
    about?: (host: Host) => string | undefined;
    start: (agentIDs: string[]) => Promise<{ id: string }>;
    extraActions?: ReactNode;
    children?: ReactNode;
    "data-testid": string;
}

// BulkStartDialog starts a bulk task: which of the hosts, what the action
// needs to know (children), a confirmation. The task's page takes over from
// there.
export default function BulkStartDialog({
    projectID,
    hosts,
    selector,
    open,
    onOpenChange,
    title,
    submit,
    description,
    disabled = false,
    confirm,
    destructive = confirm === "count",
    unfit: otherwise,
    lookOnly,
    about,
    start,
    extraActions,
    children,
    "data-testid": testID,
}: Props) {
    const t = useT();
    const unfit = (h: Host) => (h.look_only && lookOnly !== false ? (lookOnly ?? t("hosts:bulk.targets.lookOnly")) : otherwise?.(h));
    const openTask = useOpenTask();
    const [selected, setSelected] = useState(() => new Set(hosts.filter((h) => h.agent_id && !unfit(h)).map((h) => h.id)));
    const [typed, setTyped] = useState("");
    const [asking, setAsking] = useState(false);
    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const tooMany = n - MAX_BULK_AGENTS;
    const byCount = confirm === "count";

    async function go(here: StillHere) {
        const task = await start(agentIDs).catch((e: unknown) => {
            throw new Error(explainInstallError(e));
        });
        if (!here()) return;
        onOpenChange(false);
        openTask(task);
    }

    return (
        <>
            <FormDialog
                open={open}
                onOpenChange={onOpenChange}
                title={title(n)}
                description={
                    <>
                        {selector && (
                            <>
                                <Trans
                                    k="hosts:bulk.matched"
                                    values={{ selector }}
                                    parts={{ tags: <span className="font-mono" /> }}
                                />
                                {t("common:space")}
                            </>
                        )}
                        {description}
                    </>
                }
                submitLabel={submit(n)}
                submitDisabled={disabled || n === 0 || tooMany > 0 || (byCount && !countTyped(n, typed))}
                destructive={destructive}
                wide
                onSubmit={typeof confirm === "object" ? () => setAsking(true) : go}
                extraActions={extraActions}
                data-testid={testID}
            >
                {children}
                <BulkTargetList hosts={hosts} selected={selected} onChange={setSelected} unfit={unfit} about={about} />
                {tooMany > 0 && (
                    <p className="text-sm text-danger">
                        {t("hosts:bulk.tooMany", { max: MAX_BULK_AGENTS, n: tooMany })}
                    </p>
                )}
                {byCount && <TypedCount n={n} typed={typed} onChange={setTyped} />}
            </FormDialog>
            {typeof confirm === "object" && (
                <ConfirmDialog
                    open={asking}
                    onOpenChange={setAsking}
                    title={confirm.title(n)}
                    description={confirm.description}
                    confirmLabel={confirm.label}
                    onConfirm={go}
                    onLeave={() => onOpenChange(false)}
                >
                    {confirm.disturbs && <OthersAtWork projectID={projectID} hostIDs={[...selected]} />}
                </ConfirmDialog>
            )}
        </>
    );
}
