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
import { type AlertChannel, deleteAlertChannel, testAlertChannel, updateAlertChannel } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useAlertChannels } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";
import { plural } from "@/pages/fleet/agentUpgrades";

import AlertChannelDialog from "./AlertChannelDialog";
import ChannelMessages from "./ChannelMessages";
import { CHANNEL_EVENTS, CHANNEL_KINDS } from "./kinds";

// What is open over the page; a channel of null is a new one.
type Dialog = { do: "edit"; channel: AlertChannel | null } | { do: "turn off" | "delete"; channel: AlertChannel };

// AlertChannelsPage is where alerts can be sent, for admins.
export default function AlertChannelsPage() {
    const project = useCurrentProject();
    const { data, error, refetch } = useAlertChannels(project.id);
    const [dialog, setDialog] = useState<Dialog | null>(null);
    const { reload, turn, remove, test } = useChannelActions(project.id);
    const { mutate: turnOn } = turn;
    const { mutate: send } = test;
    const testing = test.isPending ? test.variables.id : undefined;
    // Its messages are not asked for any more, also while the row is still there.
    const removing = remove.isPending || remove.isSuccess ? remove.variables.id : undefined;
    const columns = useMemo(
        () =>
            channelColumns({
                testing,
                test: send,
                turn: (channel, on) => (on ? turnOn({ channel, on }) : setDialog({ do: "turn off", channel })),
                open: setDialog,
            }),
        [testing, send, turnOn],
    );
    const add = (
        <Button size="sm" onClick={() => setDialog({ do: "edit", channel: null })}>
            <Plus />
            Add channel
        </Button>
    );
    return (
        <PageBody>
            <Alert title="How messages are sent">
                <ul className="list-disc pl-4">
                    <li>A rule sends its alerts to the channels chosen in it. Without one, alerts are only shown here.</li>
                    <li>A channel can also be told of other events, such as a host that goes offline or a terminal that is opened.</li>
                    <li>A channel gets at most one message in 30 seconds, by email one in 5 minutes. It lists up to 50 alerts and 50 hosts and always gives their number.</li>
                    <li>That an alert is over is sent once it has been over for 10 minutes. One that comes back sooner sends nothing.</li>
                    <li>A message that does not arrive is tried 8 times over about 12 hours.</li>
                </ul>
            </Alert>
            <DataTable<AlertChannel>
                mode="complete"
                id="alert-channels"
                noun="channel"
                state={FIXED_TABLE}
                columns={columns}
                rows={data?.channels}
                error={error}
                refetch={refetch}
                rowID={(w) => w.id}
                detail={(w) => w.id !== removing && <ChannelMessages projectID={project.id} channelID={w.id} />}
                toolbar={add}
                empty={
                    <StateView
                        state="empty"
                        icon={<Webhook />}
                        title="No channels"
                        description="Add one to have alerts and host events sent to a chat such as Slack or Telegram, by email, to a phone or to a service of your own."
                        action={add}
                    />
                }
            />
            {dialog?.do === "edit" && (
                <AlertChannelDialog
                    projectID={project.id}
                    channel={dialog.channel}
                    serverBot={data?.server_bot}
                    unavailableKinds={data?.unavailable}
                    onClose={() => setDialog(null)}
                    onSaved={reload}
                />
            )}
            <ConfirmDialog
                open={dialog?.do === "turn off"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Turn off “${dialog?.channel?.name}”?`}
                description="Messages that were not sent yet are given up, and what happens while it is off is not sent later. The alerts stay in the list."
                confirmLabel="Turn off"
                destructive
                onConfirm={() => dialog?.channel && turn.mutateAsync({ channel: dialog.channel, on: false })}
            />
            <ConfirmDialog
                open={dialog?.do === "delete"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Delete “${dialog?.channel?.name}”?`}
                description="Its rules stop sending to it, and the record of what was sent to it is deleted. The alerts stay in the list."
                confirmLabel="Delete channel"
                destructive
                onConfirm={() => dialog?.channel && remove.mutateAsync(dialog.channel)}
            />
        </PageBody>
    );
}

function useChannelActions(projectID: string) {
    const client = useQueryClient();
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
    const turn = useMutation({
        mutationFn: ({ channel, on }: { channel: AlertChannel; on: boolean }) =>
            updateAlertChannel(projectID, channel.id, { enabled: on }),
        onSuccess: (_, { channel, on }) => toast.success(`“${channel.name}” is ${on ? "on" : "off"}`),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(`Could not turn it on: ${humanizeError(e)}`),
        onSettled: reload,
    });
    const remove = useMutation({
        mutationFn: (channel: AlertChannel) => deleteAlertChannel(projectID, channel.id),
        onSuccess: (_, channel) => toast.success(`“${channel.name}” is deleted`),
        onSettled: reload,
    });
    const test = useMutation({
        mutationFn: (channel: AlertChannel) => testAlertChannel(projectID, channel.id),
        onSuccess: ({ ok, error }, channel) =>
            ok ? toast.success(`“${channel.name}” took the test message`) : toast.error(`The test message did not arrive: ${error}`),
        onError: (e) => toast.error(`Could not send a test message: ${humanizeError(e)}`),
        onSettled: reload,
    });
    return { reload, turn, remove, test };
}

interface Actions {
    /** The channel a test message is on its way to. */
    testing?: string;
    test: (channel: AlertChannel) => void;
    turn: (channel: AlertChannel, on: boolean) => void;
    open: (dialog: Dialog) => void;
}

function channelColumns({ testing, test, turn, open }: Actions): CompleteColumn<AlertChannel>[] {
    return [
        { id: "name", header: "Name", primary: true, cell: (w) => w.name },
        {
            id: "target",
            header: "Sends to",
            phone: "left",
            className: "whitespace-normal",
            cell: (w) => (
                <>
                    {CHANNEL_KINDS[w.kind]?.label ?? w.kind} · <Mono>{w.target}</Mono>
                    {w.host_events && <span className="text-text-secondary"> · host events</span>}
                    {w.events.length > 0 && (
                        <span className="text-text-secondary" title={w.events.map((e) => CHANNEL_EVENTS[e] ?? e).join("\n")}>
                            {" "}
                            · {plural(w.events.length, "other event")}
                        </span>
                    )}
                </>
            ),
        },
        {
            id: "last",
            header: "Last message",
            phone: "below",
            className: "whitespace-normal",
            cell: (w) => <LastMessage channel={w} />,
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
                    <Button size="sm" variant="ghost" aria-label={`Edit ${w.name}`} onClick={() => open({ do: "edit", channel: w })}>
                        <Pencil />
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={`Delete ${w.name}`} onClick={() => open({ do: "delete", channel: w })}>
                        <Trash2 />
                    </Button>
                </span>
            ),
        },
    ];
}

function LastMessage({ channel: w }: { channel: AlertChannel }) {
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
