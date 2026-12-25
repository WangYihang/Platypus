import { Plus, X } from "lucide-react";
import { type FormEvent, useState } from "react";

import InlineError from "@/components/InlineError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { type HostTag, deleteHostTag, setHostTag } from "@/lib/api";
import { formatTag } from "@/pages/fleet/tags/hostTags";
import TagFields, { type TagInput } from "@/pages/fleet/tags/TagFields";

import { type AskAccess, useAskAccess } from "./useAskAccess";
import { annotateError, useAnnotate, useHostAnnotations } from "./useHostAnnotations";
import { useT } from "@/i18n";

// HostTags is a host's tags in its heading, with the controls to change
// them for a caller who may. Tags are user content and render as text.
export default function HostTags({ projectID, hostID }: { projectID: string; hostID: string }) {
    const t = useT();
    const { data } = useHostAnnotations(projectID, hostID);
    const { ask, asking, error, dialog } = useAskAccess(projectID, data?.tags ?? NO_TAGS);
    const remove = useAnnotate(projectID, hostID, (key: string) => deleteHostTag(projectID, hostID, key));
    if (!data || (data.tags.length === 0 && !data.can_edit)) return null;
    return (
        <div className="mt-3 grid gap-2">
            <ul aria-label={t("host:tags.label")} data-testid="host-tags" className="flex flex-wrap items-center gap-2">
                {data.tags.map((tag) => (
                    <li key={tag.key} className="max-w-full">
                        <Badge className="h-6 font-mono font-normal text-text-primary">
                            <span className="truncate">{formatTag(tag)}</span>
                            {data.can_edit && (
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    aria-label={t("host:tags.remove", { tag: formatTag(tag) })}
                                    className="-mr-1.5 text-text-secondary"
                                    disabled={remove.isPending || asking}
                                    onClick={() => ask(tag.key, null, () => remove.mutateAsync(tag.key))}
                                >
                                    <X />
                                </Button>
                            )}
                        </Badge>
                    </li>
                ))}
                {data.can_edit && (
                    <li>
                        <AddTag projectID={projectID} hostID={hostID} ask={ask} />
                    </li>
                )}
            </ul>
            <InlineError error={annotateError(error ?? remove.error)} />
            {dialog}
        </div>
    );
}

const NO_TAGS: readonly HostTag[] = [];
const NO_TAG: TagInput = { key: "", value: "" };

function AddTag({ projectID, hostID, ask }: { projectID: string; hostID: string; ask: AskAccess }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const [tag, setTag] = useState(NO_TAG);
    const add = useAnnotate(
        projectID,
        hostID,
        (t: { key: string; value: string }) => setHostTag(projectID, hostID, t.key, t.value),
        () => {
            setOpen(false);
            setTag(NO_TAG);
        },
    );
    const submit = (e: FormEvent) => {
        e.preventDefault();
        const key = tag.key.trim();
        if (key) ask(key, tag.value, () => add.mutateAsync({ key, value: tag.value }));
    };
    return (
        <Popover
            open={open}
            onOpenChange={(o) => {
                setOpen(o);
                if (o) add.reset();
            }}
        >
            <PopoverTrigger asChild>
                <Button variant="ghost" size="xs" className="text-text-secondary">
                    <Plus />
                    {t("host:tags.add")}
                </Button>
            </PopoverTrigger>
            <PopoverContent align="start" aria-label={t("host:tags.add")} className="w-80 p-3">
                <form onSubmit={submit} className="grid gap-3">
                    <TagFields tag={tag} onChange={setTag} />
                    <InlineError error={annotateError(add.error)} />
                    <Button type="submit" size="sm" className="justify-self-end" disabled={!tag.key.trim()} loading={add.isPending}>
                        {t("common:actions.add")}
                    </Button>
                </form>
            </PopoverContent>
        </Popover>
    );
}
