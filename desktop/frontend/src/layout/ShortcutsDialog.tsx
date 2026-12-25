import { useState } from "react";

import Keys from "@/components/Keys";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { SHORTCUTS, type ShortcutGroup, type ShortcutID, keyLabels, offered, searchField } from "@/lib/shortcuts";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

/** The shortcuts of the page as it is now, and those of every page. */
export default function ShortcutsDialog({ open, onOpenChange }: Props) {
    const t = useT();
    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-xl">
                <DialogHeader>
                    <DialogTitle>{t("shortcuts:title")}</DialogTitle>
                    <DialogDescription>{t("shortcuts:description")}</DialogDescription>
                </DialogHeader>
                {open && <Groups />}
            </DialogContent>
        </Dialog>
    );
}

function Groups() {
    const t = useT();
    const [groups] = useState(groupsHere);
    return groups.map(([group, ids]) => (
        <section key={group} aria-label={t(`shortcuts:groups.${group}`)}>
            <h3 className="mb-1 text-xs text-text-muted">{t(`shortcuts:groups.${group}`)}</h3>
            <dl className="divide-y divide-border">
                {ids.map((id) => (
                    <div key={id} className="flex items-center justify-between gap-4 py-1.5 text-sm">
                        <dt>{t(`shortcuts:names.${id}`)}</dt>
                        <dd className="flex shrink-0 gap-1">
                            {keyLabels(id).map((keys) => (
                                <Keys key={keys}>{keys}</Keys>
                            ))}
                        </dd>
                    </div>
                ))}
            </dl>
        </section>
    ));
}

/** In the order of the list, with those of every page last. */
function groupsHere(): [ShortcutGroup, ShortcutID[]][] {
    const here = offered();
    const groups = new Map<ShortcutGroup, ShortcutID[]>();
    for (const id of Object.keys(SHORTCUTS) as ShortcutID[]) {
        if (!here.has(id) || (id === "general.search" && !searchField())) continue;
        const group = id.split(".")[0] as ShortcutGroup;
        groups.set(group, [...(groups.get(group) ?? []), id]);
    }
    return [...groups];
}
