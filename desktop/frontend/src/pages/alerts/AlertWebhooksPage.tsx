import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2, Webhook } from "lucide-react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type AlertWebhook, deleteAlertWebhook, testAlertWebhook, updateAlertWebhook } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useAlertWebhooks } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";

import AlertWebhookDialog from "./AlertWebhookDialog";
import { WEBHOOK_FORMATS } from "./kinds";

// What is open over the page; a webhook of null is a new one.
type Dialog = { do: "edit"; webhook: AlertWebhook | null } | { do: "turn off" | "delete"; webhook: AlertWebhook };

// AlertWebhooksPage is where alerts can be sent, for admins.
export default function AlertWebhooksPage() {
    const project = useCurrentProject();
    const { data, error, refetch } = useAlertWebhooks(project.id);
    const [dialog, setDialog] = useState<Dialog | null>(null);
    const { reload, turn, remove, test } = useWebhookActions(project.id);
    const { mutate: turnOn } = turn;
    const { mutate: send } = test;
    const testing = test.isPending ? test.variables.id : undefined;
    const columns = useMemo(
        () =>
            webhookColumns({
                testing,
                test: send,
                turn: (webhook, on) => (on ? turnOn({ webhook, on }) : setDialog({ do: "turn off", webhook })),
                open: setDialog,
            }),
        [testing, send, turnOn],
    );
    const add = (
        <Button size="sm" onClick={() => setDialog({ do: "edit", webhook: null })}>
            <Plus />
            Add webhook
        </Button>
    );
    return (
        <PageBody>
            <Alert title="How alerts are sent">
                <ul className="list-disc pl-4">
                    <li>A rule sends its alerts to the webhooks chosen in it. Without one, alerts are only shown here.</li>
                    <li>A webhook gets at most one message in 30 seconds. It lists up to 50 alerts and always gives their number.</li>
                    <li>That an alert is over is sent an hour later, because until then the same alert may open again without a message.</li>
                    <li>A message that does not arrive is tried 8 times over about 12 hours.</li>
                </ul>
            </Alert>
            <DataTable<AlertWebhook>
                mode="complete"
                id="alert-webhooks"
                noun="webhook"
                state={FIXED_TABLE}
                columns={columns}
                rows={data?.webhooks}
                error={error}
                refetch={refetch}
                rowID={(w) => w.id}
                toolbar={add}
                empty={
                    <StateView
                        state="empty"
                        icon={<Webhook />}
                        title="No webhooks"
                        description="Add one to have alerts sent to Slack, Feishu or a service of your own."
                        action={add}
                    />
                }
            />
            {dialog?.do === "edit" && (
                <AlertWebhookDialog projectID={project.id} webhook={dialog.webhook} onClose={() => setDialog(null)} onSaved={reload} />
            )}
            <ConfirmDialog
                open={dialog?.do === "turn off"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Turn off “${dialog?.webhook?.name}”?`}
                description="Messages that were not sent yet are given up, and what happens while it is off is not sent later. The alerts stay in the list."
                confirmLabel="Turn off"
                destructive
                onConfirm={() => dialog?.webhook && turn.mutateAsync({ webhook: dialog.webhook, on: false })}
            />
            <ConfirmDialog
                open={dialog?.do === "delete"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Delete “${dialog?.webhook?.name}”?`}
                description="Its rules stop sending to it, and the record of what was sent to it is deleted. The alerts stay in the list."
                confirmLabel="Delete webhook"
                destructive
                onConfirm={() => dialog?.webhook && remove.mutateAsync(dialog.webhook)}
            />
        </PageBody>
    );
}

function useWebhookActions(projectID: string) {
    const client = useQueryClient();
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
    const turn = useMutation({
        mutationFn: ({ webhook, on }: { webhook: AlertWebhook; on: boolean }) =>
            updateAlertWebhook(projectID, webhook.id, { enabled: on }),
        onSuccess: (_, { webhook, on }) => toast.success(`“${webhook.name}” is ${on ? "on" : "off"}`),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(`Could not turn it on: ${humanizeError(e)}`),
        onSettled: reload,
    });
    const remove = useMutation({
        mutationFn: (webhook: AlertWebhook) => deleteAlertWebhook(projectID, webhook.id),
        onSuccess: (_, webhook) => toast.success(`“${webhook.name}” is deleted`),
        onSettled: reload,
    });
    const test = useMutation({
        mutationFn: (webhook: AlertWebhook) => testAlertWebhook(projectID, webhook.id),
        onSuccess: ({ ok, error }, webhook) =>
            ok ? toast.success(`“${webhook.name}” took the test message`) : toast.error(`The test message did not arrive: ${error}`),
        onError: (e) => toast.error(`Could not send a test message: ${humanizeError(e)}`),
        onSettled: reload,
    });
    return { reload, turn, remove, test };
}

interface Actions {
    /** The webhook a test message is on its way to. */
    testing?: string;
    test: (webhook: AlertWebhook) => void;
    turn: (webhook: AlertWebhook, on: boolean) => void;
    open: (dialog: Dialog) => void;
}

function webhookColumns({ testing, test, turn, open }: Actions): CompleteColumn<AlertWebhook>[] {
    return [
        { id: "name", header: "Name", primary: true, cell: (w) => w.name },
        {
            id: "host",
            header: "Sends to",
            phone: "left",
            cell: (w) => (
                <>
                    {WEBHOOK_FORMATS[w.format]?.label ?? w.format} at <Mono>{w.host}</Mono>
                </>
            ),
        },
        {
            id: "last",
            header: "Last message",
            phone: "below",
            className: "whitespace-normal",
            cell: (w) => <LastMessage webhook={w} />,
        },
        {
            id: "enabled",
            header: "On",
            phone: "beside",
            cell: (w) => <Switch aria-label={w.name} checked={w.enabled} onCheckedChange={(on) => turn(w, on)} />,
        },
        {
            id: "actions",
            header: "Actions",
            actions: true,
            phone: "below",
            cell: (w) => (
                <span className="flex justify-end gap-1">
                    <Button size="sm" variant="outline" aria-label={`Send a test to ${w.name}`} loading={testing === w.id} onClick={() => test(w)}>
                        Send test
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={`Edit ${w.name}`} onClick={() => open({ do: "edit", webhook: w })}>
                        <Pencil />
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={`Delete ${w.name}`} onClick={() => open({ do: "delete", webhook: w })}>
                        <Trash2 />
                    </Button>
                </span>
            ),
        },
    ];
}

function LastMessage({ webhook: w }: { webhook: AlertWebhook }) {
    if (w.last_error && w.last_error_at_ms) {
        return (
            <span className="text-danger">
                Failed <RelativeTime value={new Date(w.last_error_at_ms)} />: {w.last_error}
            </span>
        );
    }
    if (!w.last_ok_at_ms) return <span className="text-text-secondary">None yet</span>;
    return (
        <span className="text-text-secondary">
            Arrived <RelativeTime value={new Date(w.last_ok_at_ms)} />
        </span>
    );
}
