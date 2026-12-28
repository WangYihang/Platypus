import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { Link } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useUnsaved } from "@/components/unsaved";
import { useT } from "@/i18n";
import { projectHref } from "@/layout/nav";
import { type Alert, type AlertComment, commentAlert, deleteAlertComment, getAlert } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { personName } from "@/lib/personName";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";

const MAX_CHARACTERS = 2000;

// Comments are what people wrote about an alert, and before them what they
// wrote the last time the same happened.
export default function Comments({ alert: a, slug }: { alert: Alert; slug: string }) {
    const t = useT();
    const access = useAccess(a.project_id);
    const { data, error } = useQuery({ queryKey: qk.alert(a.project_id, a.id), queryFn: () => getAlert(a.project_id, a.id) });
    const [deleting, setDeleting] = useState<AlertComment | null>(null);
    const changed = useChanged(a.project_id);
    // What the channels were told comes from the same request and shows its error.
    if (error || !data) return null;
    const me = getSessionUser()?.id;
    const mayWrite = access.can("alerts:ack");
    const comments = data.comments ?? [];
    const mayDelete = (c: AlertComment) => access.can("alerts:manage") || (mayWrite && c.user_id === me);
    return (
        <>
            {data.last_time && <LastTime alert={a} last={data.last_time} slug={slug} />}
            {(mayWrite || comments.length > 0) && (
                <Section title={t("alerts:comments.title")}>
                    <div className="grid gap-2">
                        <List comments={comments} onDelete={(c) => (mayDelete(c) ? () => setDeleting(c) : undefined)} />
                        {mayWrite && <Write alert={a} />}
                    </div>
                </Section>
            )}
            {deleting && (
                <ConfirmDialog
                    open
                    onOpenChange={() => setDeleting(null)}
                    title={t("alerts:comments.deleteTitle")}
                    description={t("alerts:comments.deleteNote")}
                    confirmLabel={t("alerts:comments.delete")}
                    destructive
                    onConfirm={() => deleteAlertComment(a.project_id, a.id, deleting.id).then(changed)}
                />
            )}
        </>
    );
}

function useChanged(projectID: string) {
    const client = useQueryClient();
    return () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
}

function LastTime({ alert: a, last, slug }: { alert: Alert; last: NonNullable<Alert["last_time"]>; slug: string }) {
    const t = useT();
    const span = { from: clockTime(last.opened_at_ms) ?? "", to: clockTime(last.finished_at_ms ?? last.last_seen_at_ms) ?? "" };
    const same = new URLSearchParams({ kind: a.kind, ...(a.host_id && { host_id: a.host_id }) });
    return (
        <Section
            title={t("alerts:comments.lastTime")}
            aside={<Link className="hover:underline" to={`${projectHref(slug, "alerts/list")}?${same}`}>{t("alerts:comments.same")}</Link>}
        >
            <div className="grid gap-2">
                <p className="text-sm text-text-secondary">
                    {last.taken_by
                        ? t("alerts:comments.spanBy", { ...span, who: personName(t, last.taken_by_name) })
                        : t("alerts:comments.span", span)}
                </p>
                <List comments={last.comments} />
            </div>
        </Section>
    );
}

function List({ comments, onDelete }: { comments: readonly AlertComment[]; onDelete?: (c: AlertComment) => (() => void) | undefined }) {
    const t = useT();
    if (comments.length === 0) return null;
    return (
        <ul className="divide-y rounded-lg border text-sm">
            {comments.map((c) => {
                const remove = onDelete?.(c);
                return (
                    <li key={c.id} className="flex items-center gap-3 px-4 py-2.5">
                        <div className="min-w-0 grow">
                            <div className="text-text-secondary">
                                <span className="font-medium break-all text-text-primary">{personName(t, c.user_name)}</span>
                                {" · "}
                                <RelativeTime value={new Date(c.created_at_ms)} />
                            </div>
                            <p className="break-words whitespace-pre-wrap">{c.body}</p>
                        </div>
                        {remove && (
                            <Button size="icon-sm" variant="ghost" aria-label={t("alerts:comments.delete")} onClick={remove}>
                                <Trash2 />
                            </Button>
                        )}
                    </li>
                );
            })}
        </ul>
    );
}

function Write({ alert: a }: { alert: Alert }) {
    const t = useT();
    const [body, setBody] = useState("");
    const changed = useChanged(a.project_id);
    const { mutate, isPending, error } = useMutation({
        mutationFn: () => commentAlert(a.project_id, a.id, body),
        onSuccess: () => {
            setBody("");
            return changed();
        },
    });
    const length = Array.from(body.trim()).length;
    useUnsaved(length > 0);
    return (
        <form
            className="grid gap-2"
            onSubmit={(e) => {
                e.preventDefault();
                mutate();
            }}
        >
            <Textarea aria-label={t("alerts:comments.title")} placeholder={t("alerts:comments.placeholder")} value={body} onChange={(e) => setBody(e.target.value)} />
            <div className="flex items-center gap-3">
                <Button type="submit" size="sm" loading={isPending} disabled={length === 0 || length > MAX_CHARACTERS}>
                    {t("alerts:comments.post")}
                </Button>
                <span className="text-xs text-text-secondary">
                    {length > MAX_CHARACTERS ? t("alerts:comments.tooLong", { n: length, most: MAX_CHARACTERS }) : t("alerts:comments.whoReads")}
                </span>
            </div>
            {error && <InlineError error={error} what={t("alerts:comments.failed")} />}
        </form>
    );
}
