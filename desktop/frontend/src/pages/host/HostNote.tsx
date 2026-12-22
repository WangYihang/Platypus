import { Pencil } from "lucide-react";
import { useState } from "react";

import Card from "@/components/Card";
import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { HOST_NOTE_MAX_BYTES, setHostNote } from "@/lib/api";
import { cn } from "@/lib/cn";
import { fromNow } from "@/lib/time";

import { annotateError, useAnnotate, useHostAnnotations } from "./useHostAnnotations";

const byteLength = (s: string) => new TextEncoder().encode(s).length;

// HostNote is the free text people leave about a host. It is user content
// and renders as text.
export default function HostNote({ projectID, hostID }: { projectID: string; hostID: string }) {
    const query = useHostAnnotations(projectID, hostID);
    const [draft, setDraft] = useState<string | null>(null);
    const save = useAnnotate(
        projectID,
        hostID,
        (note: string) => setHostNote(projectID, hostID, note),
        () => setDraft(null),
    );
    const data = query.data;
    if (!data) return <InlineError error={query.error} what="Could not load the note and tags" onRetry={query.refetch} />;
    const { note, can_edit: canEdit } = data;
    if (!note.note && !canEdit) return null;

    if (canEdit && draft !== null) {
        const bytes = byteLength(draft);
        return (
            <Card data-testid="host-note">
                <div className="grid gap-2">
                    <Textarea
                        aria-label="Note"
                        autoFocus
                        rows={4}
                        value={draft}
                        onChange={(e) => setDraft(e.target.value)}
                        className="max-h-80"
                    />
                    <InlineError error={annotateError(save.error)} />
                    <div className="flex items-center gap-2">
                        <Button size="sm" loading={save.isPending} onClick={() => save.mutate(draft)}>
                            Save
                        </Button>
                        <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => setDraft(null)}>
                            Cancel
                        </Button>
                        <span className={cn("ml-auto text-xs", bytes > HOST_NOTE_MAX_BYTES ? "text-danger" : "text-text-muted")}>
                            {bytes} / {HOST_NOTE_MAX_BYTES} bytes
                        </span>
                    </div>
                </div>
            </Card>
        );
    }
    return (
        <Card data-testid="host-note">
            <section aria-label="Note" className="-my-1 -mr-1 flex items-start justify-between gap-4">
                <div className="min-w-0">
                    <p
                        data-testid="host-note-text"
                        className={cn("max-w-[80ch] text-base break-words whitespace-pre-wrap", !note.note && "text-text-muted")}
                    >
                        {note.note || "No note yet."}
                    </p>
                    {note.updated_by && (
                        <p className="mt-0.5 text-xs text-text-secondary">
                            Note by {note.updated_by}
                            {note.updated_at_unix ? `, ${fromNow(new Date(note.updated_at_unix * 1000))}` : ""}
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
                        {note.note ? "Edit" : "Add"} <span className="sr-only">note</span>
                    </Button>
                )}
            </section>
        </Card>
    );
}
