import { type ComponentType, type ReactNode, Suspense, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowUpCircle, Cable, FileUp, KeyRound, Layers, PackageCheck, Puzzle, Tag, Terminal } from "lucide-react";
import { toast } from "sonner";

import { asDialog, lazyPart } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Host } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import type { Permission } from "@/lib/permissions";
import { useAccess } from "@/lib/useAccess";

import { type BulkDialogProps } from "./BulkStartDialog";
import { selectorLabel } from "./bulkTargets";
import { type TextKey, useT, withTexts } from "@/i18n";

const BulkAddKeyDialog = lazyPart(withTexts(() => import("./BulkAddKeyDialog"), "hosts", "plugins"), asDialog);
const BulkConnectDialog = lazyPart(withTexts(() => import("./BulkConnectDialog"), "hosts", "plugins"), asDialog);
const BulkExecDialog = lazyPart(withTexts(() => import("./BulkExecDialog"), "hosts", "plugins"), asDialog);
const BulkInstallPluginDialog = lazyPart(withTexts(() => import("./BulkInstallPluginDialog"), "hosts", "plugins"), asDialog);
const BulkSendFileDialog = lazyPart(withTexts(() => import("./BulkSendFileDialog"), "hosts", "plugins"), asDialog);
const BulkTagDialog = lazyPart(withTexts(() => import("./BulkTagDialog"), "hosts"), asDialog);
const BulkUpdatesDialog = lazyPart(withTexts(() => import("./BulkUpdatesDialog"), "hosts", "plugins"), asDialog);
const BulkUpgradeDialog = lazyPart(withTexts(() => import("./BulkUpgradeDialog"), "hosts", "plugins"), asDialog);

export interface BulkAction {
    label: TextKey;
    Icon: ComponentType;
    Dialog: ComponentType<BulkDialogProps>;
    /** The least role the server lets do it. */
    needs: Permission;
}

// What can be done to many hosts at once, in the selection bar and in
// the menu for a tag filter.
const BULK_ACTIONS: readonly BulkAction[] = [
    { label: "hosts:bulk.exec.menu", Icon: Terminal, Dialog: BulkExecDialog, needs: "hosts:exec" },
    { label: "hosts:bulk.connect.menu", Icon: Cable, Dialog: BulkConnectDialog, needs: "hosts:exec" },
    { label: "hosts:bulk.updates.menu", Icon: PackageCheck, Dialog: BulkUpdatesDialog, needs: "hosts:exec" },
    { label: "hosts:bulk.addKey.menu", Icon: KeyRound, Dialog: BulkAddKeyDialog, needs: "hosts:exec" },
    { label: "hosts:bulk.sendFile.menu", Icon: FileUp, Dialog: BulkSendFileDialog, needs: "files:write" },
    { label: "hosts:bulk.tag.menu", Icon: Tag, Dialog: BulkTagDialog, needs: "hosts:annotate" },
    { label: "hosts:bulk.upgrade.menu", Icon: ArrowUpCircle, Dialog: BulkUpgradeDialog, needs: "hosts:upgrade" },
    { label: "hosts:bulk.install.menu", Icon: Puzzle, Dialog: BulkInstallPluginDialog, needs: "plugins:manage" },
];

/** Opens an action on hosts; selector says how they were chosen. */
export type StartBulkAction = (action: BulkAction, hosts: Host[], selector?: string) => void;

interface BulkActions {
    /** What the caller may do; none for a viewer. */
    actions: readonly BulkAction[];
    start: StartBulkAction;
    dialog: ReactNode;
}

// useBulkActions holds the open dialog. It works on the hosts it was
// opened with, so a list refresh does not change what is confirmed, and
// it stays when the selection or the filter that led to it is gone.
export function useBulkActions(projectID: string): BulkActions {
    const { can } = useAccess(projectID);
    const [open, setOpen] = useState<{ action: BulkAction; hosts: Host[]; selector: string; key: number } | null>(null);
    return {
        actions: BULK_ACTIONS.filter((a) => can(a.needs)),
        start: (action, hosts, selector = "") => setOpen({ action, hosts, selector, key: Date.now() }),
        dialog: open && (
            <Suspense fallback={null}>
                <open.action.Dialog
                    key={open.key}
                    projectID={projectID}
                    hosts={open.hosts}
                    selector={open.selector}
                    open
                    onOpenChange={(o) => !o && setOpen(null)}
                />
            </Suspense>
        ),
    };
}

/** The actions as buttons, for the selection bar. */
export function BulkActionButtons({ hosts, actions, start }: { hosts: Host[] } & Pick<BulkActions, "actions" | "start">) {
    const t = useT();
    return actions.map((a) => (
        <Button key={a.label} size="sm" variant="outline" onClick={() => start(a, hosts)}>
            <a.Icon />
            {t(a.label)}
        </Button>
    ));
}

// TagBulkMenu acts on every host a tag filter matches (#502), loaded or
// not. It shows only while a tag filter is on and some host matches.
export function TagBulkMenu({
    tags,
    total,
    loadAll,
    actions,
    start,
}: {
    tags: readonly string[];
    /** How many hosts match, over all pages. */
    total: number;
    loadAll: () => Promise<Host[]>;
} & Pick<BulkActions, "actions" | "start">) {
    const t = useT();
    const load = useMutation({
        mutationFn: async (action: BulkAction) => start(action, await loadAll(), selectorLabel(tags)),
        onError: (e) => toast.error(t("hosts:bulk.loadFailed", { error: humanizeError(e) })),
    });
    if (tags.length === 0 || total === 0 || actions.length === 0) return null;
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button variant="outline" size="sm" data-testid="bulk-actions" loading={load.isPending}>
                    <Layers />
                    {t("hosts:bulk.menu", { n: total })}
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
                <DropdownMenuLabel className="text-xs">
                    {t("hosts:bulk.matching", { count: total, tags: tags.join(", ") })}
                </DropdownMenuLabel>
                {actions.map((a) => (
                    <DropdownMenuItem key={a.label} onSelect={() => load.mutate(a)}>
                        <a.Icon />
                        {t(a.label)}
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
