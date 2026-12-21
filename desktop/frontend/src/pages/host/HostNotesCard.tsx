import { FormEvent, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, X } from "lucide-react";

import Card from "@/components/Card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import {
    HOST_NOTE_MAX_BYTES,
    HOST_TAG_KEY_MAX,
    HOST_TAG_VALUE_MAX,
    deleteHostTag,
    getHostAnnotations,
    setHostNote,
    setHostTag,
} from "@/lib/api";
import { deniedPermission } from "@/lib/deniedPermission";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { formatTag } from "@/pages/fleet/tags/hostTags";

interface Props {
    projectID: string;
    hostID: string;
}

// annotateError turns a failed edit into a line for the card. The
// server is authoritative on both permission and validation, so its
// message is shown as is.
function annotateError(e: unknown): string {
    const perm = deniedPermission(e);
    if (perm) return `You need the ${perm} permission to edit notes and tags.`;
    return humanizeError(e);
}

const byteLength = (s: string) => new TextEncoder().encode(s).length;

// HostNotesCard shows a host's free-text note and its key=value tags
// (#501) and, when the caller holds hosts:annotate (the server says so
// in can_edit), lets them edit the note and add or remove tags. Notes
// and tags are user content and render as plain text only.
export default function HostNotesCard({ projectID, hostID }: Props) {
    const queryClient = useQueryClient();
    const query = useQuery({
        queryKey: qk.hostAnnotations(projectID, hostID),
        queryFn: () => getHostAnnotations(projectID, hostID),
    });
    const [draft, setDraft] = useState<string | null>(null);
    const [tagKey, setTagKey] = useState("");
    const [tagValue, setTagValue] = useState("");
    const [error, setError] = useState<string | null>(null);

    // After any edit, reload the annotations and the host list (its
    // tag chips and tag filter).
    const onSuccess = () => {
        setError(null);
        void queryClient.invalidateQueries({ queryKey: qk.hostAnnotations(projectID, hostID) });
        void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
    };
    const onError = (e: unknown) => {
        setError(annotateError(e));
        // A 403 may mean the caller's role changed: refresh can_edit.
        if (deniedPermission(e)) {
            void queryClient.invalidateQueries({ queryKey: qk.hostAnnotations(projectID, hostID) });
        }
    };

    const saveNote = useMutation({
        mutationFn: (note: string) => setHostNote(projectID, hostID, note),
        onSuccess: () => {
            setDraft(null);
            onSuccess();
        },
        onError,
    });
    const addTag = useMutation({
        mutationFn: (t: { key: string; value: string }) =>
            setHostTag(projectID, hostID, t.key, t.value),
        onSuccess: () => {
            setTagKey("");
            setTagValue("");
            onSuccess();
        },
        onError,
    });
    const removeTag = useMutation({
        mutationFn: (key: string) => deleteHostTag(projectID, hostID, key),
        onSuccess,
        onError,
    });

    const data = query.data;
    const canEdit = data?.can_edit ?? false;
    const editing = canEdit && draft !== null;

    const submitTag = (e: FormEvent) => {
        e.preventDefault();
        const key = tagKey.trim();
        if (key) addTag.mutate({ key, value: tagValue });
    };

    let body;
    if (query.isLoading) {
        body = <div className="text-sm text-muted-foreground">Loading…</div>;
    } else if (query.error) {
        body = (
            <div role="alert" className="text-sm text-destructive">
                Failed to load notes and tags: {humanizeError(query.error)}
            </div>
        );
    } else if (data) {
        const noteBytes = draft === null ? 0 : byteLength(draft);
        body = (
            <div className="flex flex-col gap-4">
                <section aria-label="Tags" className="flex flex-col gap-2">
                    {data.tags.length === 0 ? (
                        <span className="text-sm text-muted-foreground">No tags.</span>
                    ) : (
                        <ul data-testid="host-notes-tags" className="flex flex-wrap gap-1.5">
                            {data.tags.map((t) => {
                                const tag = formatTag(t);
                                return (
                                    <li key={t.key}>
                                        <Badge variant="outline" className="font-mono text-[11px]">
                                            {tag}
                                            {canEdit && (
                                                <button
                                                    type="button"
                                                    aria-label={`Remove tag ${tag}`}
                                                    title={`Remove tag ${tag}`}
                                                    className="-mr-1 cursor-pointer rounded-full p-0.5 text-muted-foreground hover:text-foreground disabled:opacity-50"
                                                    disabled={removeTag.isPending}
                                                    onClick={() => removeTag.mutate(t.key)}
                                                >
                                                    <X className="size-3" />
                                                </button>
                                            )}
                                        </Badge>
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                    {canEdit && (
                        <form onSubmit={submitTag} className="flex flex-wrap items-center gap-2">
                            <Input
                                aria-label="Tag key"
                                placeholder="key"
                                title="Letters, digits and - _ . : /"
                                maxLength={HOST_TAG_KEY_MAX}
                                value={tagKey}
                                onChange={(e) => setTagKey(e.target.value)}
                                className="h-8 w-40 font-mono"
                            />
                            <span className="text-muted-foreground">=</span>
                            <Input
                                aria-label="Tag value"
                                placeholder="value (optional)"
                                maxLength={HOST_TAG_VALUE_MAX}
                                value={tagValue}
                                onChange={(e) => setTagValue(e.target.value)}
                                className="h-8 w-48 font-mono"
                            />
                            <Button
                                type="submit"
                                size="sm"
                                variant="outline"
                                disabled={!tagKey.trim() || addTag.isPending}
                            >
                                Add tag
                            </Button>
                        </form>
                    )}
                </section>

                <section aria-label="Note" className="flex flex-col gap-2">
                    {editing ? (
                        <>
                            <Textarea
                                aria-label="Note"
                                autoFocus
                                rows={4}
                                value={draft ?? ""}
                                onChange={(e) => setDraft(e.target.value)}
                                className="max-h-80"
                            />
                            <div className="flex items-center gap-2">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={saveNote.isPending}
                                    onClick={() => saveNote.mutate(draft ?? "")}
                                >
                                    {saveNote.isPending ? "Saving…" : "Save"}
                                </Button>
                                <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={saveNote.isPending}
                                    onClick={() => {
                                        setDraft(null);
                                        setError(null);
                                    }}
                                >
                                    Cancel
                                </Button>
                                <span
                                    className={`ml-auto text-xs ${noteBytes > HOST_NOTE_MAX_BYTES ? "text-destructive" : "text-muted-foreground"}`}
                                >
                                    {noteBytes} / {HOST_NOTE_MAX_BYTES} bytes
                                </span>
                            </div>
                        </>
                    ) : data.note.note ? (
                        <>
                            <div
                                data-testid="host-note-text"
                                className="text-sm break-words whitespace-pre-wrap"
                            >
                                {data.note.note}
                            </div>
                            {data.note.updated_by && (
                                <div className="text-xs text-muted-foreground">
                                    Updated by {data.note.updated_by}
                                    {data.note.updated_at_unix
                                        ? ` · ${fromNow(new Date(data.note.updated_at_unix * 1000).toISOString())}`
                                        : ""}
                                </div>
                            )}
                        </>
                    ) : (
                        <span className="text-sm text-muted-foreground">No note.</span>
                    )}
                </section>

                {error && (
                    <div role="alert" className="text-sm text-destructive">
                        {error}
                    </div>
                )}
            </div>
        );
    }

    return (
        <Card
            data-testid="host-notes-card"
            header={
                <span className="flex w-full items-center justify-between gap-2">
                    <span>Notes &amp; tags</span>
                    {canEdit && !editing && (
                        <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            onClick={() => {
                                setDraft(data?.note.note ?? "");
                                setError(null);
                            }}
                        >
                            <Pencil />
                            {data?.note.note ? "Edit note" : "Add note"}
                        </Button>
                    )}
                    {data && !canEdit && (
                        <span className="text-xs font-normal text-muted-foreground">
                            Read-only
                        </span>
                    )}
                </span>
            }
            padding={5}
        >
            {body}
        </Card>
    );
}
