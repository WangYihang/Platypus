import { Plus, X } from "lucide-react";
import { type FormEvent, useState } from "react";

import InlineError from "@/components/InlineError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { HOST_TAG_KEY_MAX, HOST_TAG_VALUE_MAX, deleteHostTag, setHostTag } from "@/lib/api";
import { formatTag } from "@/pages/fleet/tags/hostTags";

import { annotateError, useAnnotate, useHostAnnotations } from "./useHostAnnotations";

// HostTags is a host's tags in its heading, with the controls to change
// them for a caller who may. Tags are user content and render as text.
export default function HostTags({ projectID, hostID }: { projectID: string; hostID: string }) {
    const { data } = useHostAnnotations(projectID, hostID);
    const remove = useAnnotate(projectID, hostID, (key: string) => deleteHostTag(projectID, hostID, key));
    if (!data || (data.tags.length === 0 && !data.can_edit)) return null;
    return (
        <div className="mt-3 grid gap-2">
            <ul aria-label="Tags" data-testid="host-tags" className="flex flex-wrap items-center gap-2">
                {data.tags.map((t) => (
                    <li key={t.key} className="max-w-full">
                        <Badge className="h-6 font-mono font-normal text-text-primary">
                            <span className="truncate">{formatTag(t)}</span>
                            {data.can_edit && (
                                <Button
                                    variant="ghost"
                                    size="icon-xs"
                                    aria-label={`Remove tag ${formatTag(t)}`}
                                    className="-mr-1.5 text-text-secondary"
                                    disabled={remove.isPending}
                                    onClick={() => remove.mutate(t.key)}
                                >
                                    <X />
                                </Button>
                            )}
                        </Badge>
                    </li>
                ))}
                {data.can_edit && (
                    <li>
                        <AddTag projectID={projectID} hostID={hostID} />
                    </li>
                )}
            </ul>
            <InlineError error={annotateError(remove.error)} />
        </div>
    );
}

function AddTag({ projectID, hostID }: { projectID: string; hostID: string }) {
    const [open, setOpen] = useState(false);
    const [key, setKey] = useState("");
    const [value, setValue] = useState("");
    const add = useAnnotate(
        projectID,
        hostID,
        (t: { key: string; value: string }) => setHostTag(projectID, hostID, t.key, t.value),
        () => {
            setOpen(false);
            setKey("");
            setValue("");
        },
    );
    const submit = (e: FormEvent) => {
        e.preventDefault();
        if (key.trim()) add.mutate({ key: key.trim(), value });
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
                    Add tag
                </Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)] p-3">
                <form onSubmit={submit} className="grid gap-3">
                    <div className="flex items-center gap-2">
                        <Input
                            autoFocus
                            aria-label="Tag key"
                            placeholder="key"
                            title="Letters, digits and - _ . : /"
                            maxLength={HOST_TAG_KEY_MAX}
                            value={key}
                            onChange={(e) => setKey(e.target.value)}
                            className="h-8 font-mono"
                        />
                        <span className="text-text-muted">=</span>
                        <Input
                            aria-label="Tag value"
                            placeholder="value, if any"
                            maxLength={HOST_TAG_VALUE_MAX}
                            value={value}
                            onChange={(e) => setValue(e.target.value)}
                            className="h-8 font-mono"
                        />
                    </div>
                    <InlineError error={annotateError(add.error)} />
                    <Button type="submit" size="sm" className="justify-self-end" disabled={!key.trim()} loading={add.isPending}>
                        Add
                    </Button>
                </form>
            </PopoverContent>
        </Popover>
    );
}
