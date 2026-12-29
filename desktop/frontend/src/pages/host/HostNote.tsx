import { Pencil } from "lucide-react";
import { useState } from "react";

import Card from "@/components/Card";
import InlineError from "@/components/InlineError";
import { useUnsaved } from "@/components/unsaved";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { HOST_NOTE_MAX_BYTES, setHostNote } from "@/lib/api";
import { cn } from "@/lib/cn";
import { fromNow } from "@/lib/time";

import { annotateError, useAnnotate, useHostAnnotations } from "./useHostAnnotations";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

const byteLength = (s: string) => new TextEncoder().encode(s).length;

/** Whether a note that is being edited is another one than the stored. */
const isChanged = (draft: string | null, stored = "") => draft !== null && draft !== stored;

// HostNote is the free text people leave about a host. It is user content
// and renders as text.
export default function HostNote({ projectID, hostID }: { projectID: string; hostID: string }) {
    const t = useT();
    const query = useHostAnnotations(projectID, hostID);
    const [draft, setDraft] = useState<string | null>(null);
    const save = useAnnotate(
        projectID,
        hostID,
        (note: string) => setHostNote(projectID, hostID, note),
        () => setDraft(null),
    );
    useUnsaved(isChanged(draft, query.data?.note.note));
    const data = query.data;
    if (!data) return <InlineError error={query.error} what={t("host:note.failed")} onRetry={query.refetch} />;
    const { note, can_edit: canEdit } = data;
    if (!note.note && !canEdit) return null;

    if (canEdit && draft !== null) {
        const bytes = byteLength(draft);
        return (
            <Card data-testid="host-note">
                <div className="grid gap-2">
                    <Textarea
                        aria-label={t("host:note.label")}
                        autoFocus
                        rows={4}
                        value={draft}
                        onChange={(e) => setDraft(e.target.value)}
                        className="max-h-80"
                    />
                    <InlineError error={annotateError(save.error)} />
                    <div className="flex items-center gap-2">
                        <Button size="sm" loading={save.isPending} onClick={() => save.mutate(draft)}>
                            {t("common:actions.save")}
                        </Button>
                        <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => setDraft(null)}>
                            {t("common:actions.cancel")}
                        </Button>
                        <span className={cn("ml-auto text-xs", bytes > HOST_NOTE_MAX_BYTES ? "text-danger" : "text-text-muted")}>
                            {t("host:note.bytes", { n: bytes, max: HOST_NOTE_MAX_BYTES })}
                        </span>
                    </div>
                </div>
            </Card>
        );
    }
    return (
        <Card data-testid="host-note">
            <section aria-label={t("host:note.label")} className="-my-1 -mr-1 flex items-start justify-between gap-4">
                <div className="min-w-0">
                    <p
                        data-testid="host-note-text"
                        className={cn("max-w-[80ch] text-base break-words whitespace-pre-wrap", !note.note && "text-text-muted")}
                    >
                        {note.note || t("host:note.none")}
                    </p>
                    {note.updated_by && (
                        <p className="mt-0.5 text-xs text-text-secondary">
                            {note.updated_at_unix
                                ? t("host:note.byAt", { user: note.updated_by, time: fromNow(new Date(note.updated_at_unix * 1000)) })
                                : t("host:note.by", { user: note.updated_by })}
                        </p>
                    )}
                </div>
                {canEdit && (
                    <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                            save.reset();
                            setDraft(note.note);
                        }}
                    >
                        <Pencil />
                        <Trans k={note.note ? "host:note.edit" : "host:note.add"} parts={{ more: <span className="sr-only" /> }} />
                    </Button>
                )}
            </section>
        </Card>
    );
}
