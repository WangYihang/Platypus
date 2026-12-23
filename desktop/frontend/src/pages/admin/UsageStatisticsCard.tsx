import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";

import Card from "@/components/Card";
import CheckboxLabel from "@/components/CheckboxLabel";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import SettingRow from "@/components/SettingRow";
import UsageDocument from "@/components/UsageDocument";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { locale, useT } from "@/i18n";
import { deleteUsageStatistics, getUsageStatistics, shareUsageStatistics, type UsageStatistics } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

const date = (at: string) => new Date(at).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" });

type Question = "stop" | "delete" | "renew";

// UsageStatisticsCard is the part of the server settings about the usage
// statistics. A server without an address to send them to has none.
export default function UsageStatisticsCard() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.usageStatistics(), queryFn: getUsageStatistics });
    if (error) return <InlineError error={error} what={t("statistics:what")} onRetry={refetch} />;
    if (!data?.available) return null;
    return (
        <Card header={t("statistics:title")} data-testid="usage-statistics">
            <Sharing state={data} />
        </Card>
    );
}

function Sharing({ state }: { state: UsageStatistics }) {
    const t = useT();
    const client = useQueryClient();
    const [question, setQuestion] = useState<Question | null>(null);
    const [error, setError] = useState<unknown>(null);
    const [notDeleted, setNotDeleted] = useState<unknown>(null);
    const show = (now: UsageStatistics) => client.setQueryData(qk.usageStatistics(), now);

    async function share(yes: boolean) {
        setError(null);
        show(await shareUsageStatistics(yes));
    }
    // It has to be plain if nothing was deleted, also after the dialog.
    async function remove(done: string) {
        setNotDeleted(null);
        try {
            show(await deleteUsageStatistics());
            toast.success(done);
        } catch (e) {
            setNotDeleted(e);
        }
    }
    function change(yes: boolean) {
        if (yes) share(true).catch(setError);
        else setQuestion("stop");
    }
    const { document, fields = [], last } = state;
    return (
        <div className="flex flex-col gap-3 text-sm">
            <SettingRow
                htmlFor="usage-statistics-share"
                label={t("statistics:share")}
                borderless={!state.id}
                description={<About state={state} />}
            >
                <Switch
                    id="usage-statistics-share"
                    checked={state.sharing && !state.off}
                    disabled={state.off}
                    onCheckedChange={change}
                />
            </SettingRow>
            <InlineError error={error} />
            {state.id && (
                <SettingRow
                    borderless
                    label={t("statistics:id.title")}
                    description={
                        <>
                            <Mono>{state.id}</Mono>
                            <p className="mt-1">{t(state.sharing ? "statistics:id.sharing" : "statistics:id.stopped")}</p>
                        </>
                    }
                >
                    <Button size="sm" variant="outline" onClick={() => setQuestion(state.sharing ? "renew" : "delete")}>
                        {t(state.sharing ? "statistics:renew.action" : "statistics:delete.action")}
                    </Button>
                </SettingRow>
            )}
            <InlineError error={notDeleted} what={t("statistics:delete.failed")} />
            {document && <UsageDocument title={t("statistics:document.now")} document={document} fields={fields} />}
            {last?.ok && <UsageDocument title={t("statistics:document.last")} document={last.document} fields={fields} />}

            <StopDialog
                open={question === "stop"}
                onClose={() => setQuestion(null)}
                sent={!!last}
                onStop={async (alsoDelete) => {
                    await share(false);
                    if (alsoDelete) await remove(t("statistics:delete.done"));
                }}
            />
            <ConfirmDialog
                open={question === "delete"}
                onOpenChange={() => setQuestion(null)}
                title={t("statistics:delete.title")}
                description={t("statistics:delete.text")}
                confirmLabel={t("statistics:delete.action")}
                destructive
                onConfirm={() => remove(t("statistics:delete.done"))}
            />
            <ConfirmDialog
                open={question === "renew"}
                onOpenChange={() => setQuestion(null)}
                title={t("statistics:renew.title")}
                description={t("statistics:renew.text")}
                confirmLabel={t("statistics:renew.action")}
                destructive
                onConfirm={() => remove(t("statistics:renew.done"))}
            />
        </div>
    );
}

// About says what is sent, and when it was and will be.
function About({ state: { off, ask, id, next, last, keep_days } }: { state: UsageStatistics }) {
    const t = useT();
    return (
        <div className="flex flex-col gap-1">
            <p>{t("statistics:about")}</p>
            <p>{t("statistics:number", { days: keep_days })}</p>
            {off && <p className="text-text-primary">{t("statistics:off")}</p>}
            {ask && id && <p className="text-text-primary">{t("statistics:ask.changed")}</p>}
            {last && (
                <p className="text-text-primary">
                    {last.ok
                        ? t("statistics:last.ok", { when: date(last.at) })
                        : t("statistics:last.failed", { when: date(last.at), error: last.error ?? "" })}
                </p>
            )}
            {next && <p className="text-text-primary">{t("statistics:next", { when: date(next) })}</p>}
        </div>
    );
}

function StopDialog({
    open,
    onClose,
    sent,
    onStop,
}: {
    open: boolean;
    onClose: () => void;
    sent: boolean;
    onStop: (alsoDelete: boolean) => Promise<void>;
}) {
    const t = useT();
    const [alsoDelete, setAlsoDelete] = useState(false);
    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onClose}
            title={t("statistics:stop.title")}
            description={t("statistics:stop.text")}
            confirmLabel={t("statistics:stop.action")}
            onConfirm={() => onStop(sent && alsoDelete)}
        >
            {sent && (
                <CheckboxLabel checked={alsoDelete} onChange={setAlsoDelete}>
                    {t("statistics:stop.delete")}
                </CheckboxLabel>
            )}
        </ConfirmDialog>
    );
}
