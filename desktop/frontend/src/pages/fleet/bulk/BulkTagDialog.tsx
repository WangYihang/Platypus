import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import AccessChanges from "@/components/AccessChanges";
import OptionSelect from "@/components/OptionSelect";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { bulkTagHosts, type Host, MAX_BULK_TAG_HOSTS } from "@/lib/api";
import { type TagChange, useAccessChanges, withTag } from "@/lib/hostLimit";
import { qk } from "@/lib/queryKeys";

import { formatTag } from "../tags/hostTags";
import TagFields from "../tags/TagFields";
import { useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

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
    const t = useT();
    const queryClient = useQueryClient();
    const [remove, setRemove] = useState(false);
    const [tag, setTag] = useState({ key: "", value: "" });
    const [oldKey, setOldKey] = useState("");
    const keys = useMemo(() => tagKeys(hosts), [hosts]);
    const key = remove ? oldKey : tag.key.trim();
    const tooMany = hosts.length > MAX_BULK_TAG_HOSTS;

    const { changes, error } = useAccessChanges(projectID, open && key ? hosts.map((h): TagChange => withTag(h.tags ?? [], key, remove ? null : tag.value)) : []);

    async function save(here: StillHere) {
        const { changed } = await bulkTagHosts(projectID, {
            host_ids: hosts.map((h) => h.id),
            ...(remove ? { key, remove } : { key, value: tag.value }),
        });
        const name = remove ? key : formatTag({ key, value: tag.value });
        toast.success(t(remove ? "hosts:bulk.tag.removed" : "hosts:bulk.tag.added", { tag: name, count: changed }));
        void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
        void queryClient.invalidateQueries({ queryKey: ["hostAnnotations", projectID] });
        if (here()) onOpenChange(false);
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("hosts:bulk.tag.title", { count: hosts.length })}
            description={
                tooMany
                    ? t("hosts:bulk.tag.tooMany", { max: MAX_BULK_TAG_HOSTS })
                    : t("hosts:bulk.tag.hint")
            }
            submitLabel={remove ? t("hosts:bulk.tag.remove") : t("hosts:bulk.tag.add")}
            submitDisabled={!key || tooMany}
            onSubmit={save}
        >
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                aria-label={t("hosts:bulk.tag.what")}
                value={remove ? "remove" : "add"}
                onValueChange={(v) => v && setRemove(v === "remove")}
            >
                <ToggleGroupItem value="add">{t("common:actions.add")}</ToggleGroupItem>
                <ToggleGroupItem value="remove">{t("common:actions.remove")}</ToggleGroupItem>
            </ToggleGroup>
            {remove ? (
                <OptionSelect
                    aria-label={t("hosts:bulk.tag.which")}
                    className="w-full"
                    placeholder={t("hosts:bulk.tag.choose")}
                    value={oldKey}
                    onChange={setOldKey}
                    options={keys.map(([k, n]) => ({ value: k, label: t("hosts:bulk.tag.option", { key: k, count: n }) }))}
                />
            ) : (
                <TagFields tag={tag} onChange={setTag} />
            )}
            <InlineError error={error} what={t("common:tagAccess.failed")} />
            <AccessChanges projectID={projectID} tag={key} changes={changes} />
        </FormDialog>
    );
}

// tagKeys lists the keys on the hosts, and on how many of them each is.
function tagKeys(hosts: readonly Host[]): [string, number][] {
    const n = new Map<string, number>();
    for (const h of hosts) for (const { key } of h.tags ?? []) n.set(key, (n.get(key) ?? 0) + 1);
    return [...n].sort(([a], [b]) => a.localeCompare(b));
}
