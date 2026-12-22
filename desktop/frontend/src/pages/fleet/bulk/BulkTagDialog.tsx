import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import FormDialog from "@/components/FormDialog";
import OptionSelect from "@/components/OptionSelect";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { bulkTagHosts, type Host, MAX_BULK_TAG_HOSTS } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { plural } from "../agentUpgrades";
import { formatTag } from "../tags/hostTags";
import TagFields from "../tags/TagFields";

// BulkTagDialog adds one tag to the chosen hosts, or removes one. The
// server changes all of them or, if one is gone, none.
export default function BulkTagDialog({
    projectID,
    hosts,
    open,
    onOpenChange,
}: {
    projectID: string;
    hosts: readonly Host[];
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const queryClient = useQueryClient();
    const [remove, setRemove] = useState(false);
    const [tag, setTag] = useState({ key: "", value: "" });
    const [oldKey, setOldKey] = useState("");
    const keys = useMemo(() => tagKeys(hosts), [hosts]);
    const key = remove ? oldKey : tag.key.trim();
    const tooMany = hosts.length > MAX_BULK_TAG_HOSTS;

    async function save() {
        const { changed } = await bulkTagHosts(projectID, {
            host_ids: hosts.map((h) => h.id),
            ...(remove ? { key, remove } : { key, value: tag.value }),
        });
        const name = remove ? key : formatTag({ key, value: tag.value });
        toast.success(`Tag ${name} ${remove ? "removed from" : "added to"} ${plural(changed, "host")}`);
        void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
        void queryClient.invalidateQueries({ queryKey: ["hostAnnotations", projectID] });
        onOpenChange(false);
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={`Tag ${plural(hosts.length, "host")}`}
            description={
                tooMany
                    ? `At most ${MAX_BULK_TAG_HOSTS} hosts can be tagged at once. Select fewer.`
                    : "Either all of these hosts change or none does. Adding a key a host already has replaces its value."
            }
            submitLabel={remove ? "Remove tag" : "Add tag"}
            submitDisabled={!key || tooMany}
            onSubmit={save}
        >
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                aria-label="What to do"
                value={remove ? "remove" : "add"}
                onValueChange={(v) => v && setRemove(v === "remove")}
            >
                <ToggleGroupItem value="add">Add</ToggleGroupItem>
                <ToggleGroupItem value="remove">Remove</ToggleGroupItem>
            </ToggleGroup>
            {remove ? (
                <OptionSelect
                    aria-label="Tag to remove"
                    className="w-full"
                    placeholder="Choose a key"
                    value={oldKey}
                    onChange={setOldKey}
                    options={keys.map(([k, n]) => ({ value: k, label: `${k} (${plural(n, "host")})` }))}
                />
            ) : (
                <TagFields tag={tag} onChange={setTag} />
            )}
        </FormDialog>
    );
}

// tagKeys lists the keys on the hosts, and on how many of them each is.
function tagKeys(hosts: readonly Host[]): [string, number][] {
    const n = new Map<string, number>();
    for (const h of hosts) for (const t of h.tags ?? []) n.set(t.key, (n.get(t.key) ?? 0) + 1);
    return [...n].sort(([a], [b]) => a.localeCompare(b));
}
