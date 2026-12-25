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
import { scheduleText } from "@/lib/schedule";
import { FIXED_TABLE } from "@/lib/useTableState";

import AlertChannelDialog from "./AlertChannelDialog";
import ChannelMessages from "./ChannelMessages";
import { eventLabel } from "./kinds";
import { type T, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import { reasonText } from "@/lib/detailText";

// What is open over the page; a channel of null is a new one.
type Dialog = { do: "edit"; channel: AlertChannel | null } | { do: "turn off" | "delete"; channel: AlertChannel };

// AlertChannelsPage is where alerts can be sent, for admins.
export default function AlertChannelsPage() {
    const t = useT();
    const project = useCurrentProject();
    const { data, error, refetch } = useAlertChannels(project.id);
    const [dialog, setDialog] = useState<Dialog | null>(null);
    const { reload, turn, remove, test } = useChannelActions(project.id);
    const { mutate: turnOn } = turn;
    const name = dialog?.channel?.name ?? "";
    const { mutate: send } = test;
    const testing = test.isPending ? test.variables.id : undefined;
    // Its messages are not asked for any more, also while the row is still there.
    const removing = remove.isPending || remove.isSuccess ? remove.variables.id : undefined;
    const columns = useMemo(
        () =>
            channelColumns(t, {
                testing,
                test: send,
                turn: (channel, on) => (on ? turnOn({ channel, on }) : setDialog({ do: "turn off", channel })),
                open: setDialog,
            }),
        [t, testing, send, turnOn],
    );
    const add = (
        <Button size="sm" onClick={() => setDialog({ do: "edit", channel: null })}>
            <Plus />
            {t("alerts:channel.add")}
        </Button>
    );
    return (
        <PageBody>
            <Alert title={t("alerts:channels.how")}>
                <ul className="list-disc pl-4">
                    <li>{t("alerts:channels.byRule")}</li>
                    <li>{t("alerts:channels.otherEvents")}</li>
                    <li>{t("alerts:channels.howOften")}</li>
                    <li>{t("alerts:channels.over")}</li>
                    <li>{t("alerts:channels.retries")}</li>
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
                        title={t("alerts:channels.none")}
                        description={t("alerts:channels.noneWhy")}
                        action={add}
                    />
                }
            />
            {dialog?.do === "edit" && (
                <AlertChannelDialog
                    projectID={project.id}
                    channel={dialog.channel}
                    serverBot={data?.server_bot}
                    serverZone={data?.time_zone}
                    unavailableKinds={data?.unavailable}
                    onClose={() => setDialog(null)}
                    onSaved={reload}
                />
            )}
            <ConfirmDialog
                open={dialog?.do === "turn off"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={t("alerts:turnOff.title", { name })}
                description={t("alerts:turnOff.channel")}
                confirmLabel={t("alerts:turnOff.do")}
                destructive
                onConfirm={() => dialog?.channel && turn.mutateAsync({ channel: dialog.channel, on: false })}
            />
            <ConfirmDialog
                open={dialog?.do === "delete"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={t("alerts:delete.title", { name })}
                description={t("alerts:delete.channel")}
                confirmLabel={t("alerts:delete.doChannel")}
                destructive
                onConfirm={() => dialog?.channel && remove.mutateAsync(dialog.channel)}
            />
        </PageBody>
    );
}

function useChannelActions(projectID: string) {
    const t = useT();
    const client = useQueryClient();
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
    const turn = useMutation({
        mutationFn: ({ channel, on }: { channel: AlertChannel; on: boolean }) =>
            updateAlertChannel(projectID, channel.id, { enabled: on }),
        onSuccess: (_, { channel, on }) => toast.success(t(on ? "alerts:channels.isOn" : "alerts:isOff", { name: channel.name })),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(t("alerts:turnOnFailed", { error: humanizeError(e) })),
        onSettled: reload,
    });
    const remove = useMutation({
        mutationFn: (channel: AlertChannel) => deleteAlertChannel(projectID, channel.id),
        onSuccess: (_, channel) => toast.success(t("alerts:delete.done", { name: channel.name })),
        onSettled: reload,
    });
    const test = useMutation({
        mutationFn: (channel: AlertChannel) => testAlertChannel(projectID, channel.id),
        onSuccess: ({ ok, error }, channel) =>
            ok
                ? toast.success(t("alerts:test.arrived", { name: channel.name }))
                : toast.error(t("alerts:test.notArrived", { error: error ?? "" })),
        onError: (e) => toast.error(t("alerts:test.notSent", { error: humanizeError(e) })),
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

function channelColumns(t: T, { testing, test, turn, open }: Actions): CompleteColumn<AlertChannel>[] {
    return [
        { id: "name", header: t("alerts:column.name"), primary: true, cell: (w) => w.name },
        {
            id: "target",
            header: t("alerts:column.sendsTo"),
            phone: "left",
            className: "whitespace-normal",
            cell: (w) => (
                <>
                    {word("alerts:channelKind", w.kind)} · <Mono>{w.target}</Mono>
                    {w.host_events && <span className="text-text-secondary"> · {t("alerts:channels.hostEvents")}</span>}
                    {w.events.length > 0 && (
                        <span className="text-text-secondary" title={w.events.map((e) => eventLabel(e)).join("\n")}>
                            {" "}
                            · {t("alerts:message.events", { count: w.events.length })}
                        </span>
                    )}
                    {w.weekly_summary && (
                        <span className="text-text-secondary" title={scheduleText({ ...w.weekly_summary, time_zone: w.time_zone })}>
                            {" "}
                            · {t("alerts:message.weeklySummary")}
                        </span>
                    )}
                </>
            ),
        },
        {
            id: "last",
            header: t("alerts:column.lastMessage"),
            phone: "below",
            className: "whitespace-normal",
            cell: (w) => <LastMessage channel={w} />,
        },
        {
            id: "enabled",
            header: t("alerts:column.on"),
            phone: "beside",
            cell: (w) => <Switch aria-label={w.name} checked={w.enabled} onCheckedChange={(on) => turn(w, on)} />,
        },
        {
            id: "actions",
            header: t("alerts:column.actions"),
            actions: true,
            phone: "below",
            cell: (w) => (
                <span className="flex justify-end gap-1">
                    <Button size="sm" variant="outline" aria-label={t("alerts:test.doFor", { name: w.name })} loading={testing === w.id} onClick={() => test(w)}>
                        {t("alerts:test.do")}
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={t("alerts:editNamed", { name: w.name })} onClick={() => open({ do: "edit", channel: w })}>
                        <Pencil />
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={t("alerts:delete.named", { name: w.name })} onClick={() => open({ do: "delete", channel: w })}>
                        <Trash2 />
                    </Button>
                </span>
            ),
        },
    ];
}

function LastMessage({ channel: w }: { channel: AlertChannel }) {
    const t = useT();
    if (w.last_error && w.last_error_at_ms) {
        return (
            <span className="text-danger">
                <Trans
                    k="alerts:channels.failed"
                    values={{ error: reasonText(w.last_error) }}
                    parts={{ time: <RelativeTime value={new Date(w.last_error_at_ms)} /> }}
                />
            </span>
        );
    }
    if (!w.last_ok_at_ms) return <span className="text-text-secondary">{t("alerts:channels.noMessage")}</span>;
    return (
        <span className="text-text-secondary">
            <Trans k="alerts:channels.arrived" parts={{ time: <RelativeTime value={new Date(w.last_ok_at_ms)} /> }} />
        </span>
    );
}
