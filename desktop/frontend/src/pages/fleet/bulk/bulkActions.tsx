import { type ComponentType, type ReactNode, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowUpCircle, Layers, Puzzle, Tag, Terminal } from "lucide-react";
import { toast } from "sonner";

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

import { plural } from "../agentUpgrades";
import BulkExecDialog from "./BulkExecDialog";
import BulkInstallPluginDialog from "./BulkInstallPluginDialog";
import BulkTagDialog from "./BulkTagDialog";
import BulkUpgradeDialog from "./BulkUpgradeDialog";
import { selectorLabel } from "./bulkTargets";

interface BulkDialogProps {
    projectID: string;
    hosts: readonly Host[];
    selector: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export interface BulkAction {
    label: string;
    Icon: ComponentType;
    Dialog: ComponentType<BulkDialogProps>;
}

// What can be done to many hosts at once, in the selection bar and in
// the menu for a tag filter.
const BULK_ACTIONS: readonly BulkAction[] = [
    { label: "Run command…", Icon: Terminal, Dialog: BulkExecDialog },
    { label: "Tag…", Icon: Tag, Dialog: BulkTagDialog },
    { label: "Upgrade…", Icon: ArrowUpCircle, Dialog: BulkUpgradeDialog },
    { label: "Install plugin…", Icon: Puzzle, Dialog: BulkInstallPluginDialog },
];

/** Opens an action on hosts; selector says how they were chosen. */
export type StartBulkAction = (action: BulkAction, hosts: Host[], selector?: string) => void;

// useBulkActions holds the open dialog. It works on the hosts it was
// opened with, so a list refresh does not change what is confirmed, and
// it stays when the selection or the filter that led to it is gone.
export function useBulkActions(projectID: string): { start: StartBulkAction; dialog: ReactNode } {
    const [open, setOpen] = useState<{ action: BulkAction; hosts: Host[]; selector: string; key: number } | null>(null);
    return {
        start: (action, hosts, selector = "") => setOpen({ action, hosts, selector, key: Date.now() }),
        dialog: open && (
            <open.action.Dialog
                key={open.key}
                projectID={projectID}
                hosts={open.hosts}
                selector={open.selector}
                open
                onOpenChange={(o) => !o && setOpen(null)}
            />
        ),
    };
}

/** The actions as buttons, for the selection bar. */
export function BulkActionButtons({ hosts, start }: { hosts: Host[]; start: StartBulkAction }) {
    return BULK_ACTIONS.map((a) => (
        <Button key={a.label} size="sm" variant="outline" onClick={() => start(a, hosts)}>
            <a.Icon />
            {a.label}
        </Button>
    ));
}

// TagBulkMenu acts on every host a tag filter matches (#502), loaded or
// not. It shows only while a tag filter is on and some host matches.
export function TagBulkMenu({
    tags,
    total,
    loadAll,
    start,
}: {
    tags: readonly string[];
    /** How many hosts match, over all pages. */
    total: number;
    loadAll: () => Promise<Host[]>;
    start: StartBulkAction;
}) {
    const load = useMutation({
        mutationFn: async (action: BulkAction) => start(action, await loadAll(), selectorLabel(tags)),
        onError: (e) => toast.error(`Could not load the matching hosts: ${humanizeError(e)}`),
    });
    if (tags.length === 0 || total === 0) return null;
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button variant="outline" size="sm" data-testid="bulk-actions" loading={load.isPending}>
                    <Layers />
                    Bulk actions ({total})
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
                <DropdownMenuLabel className="text-xs">
                    {plural(total, "host")} matching {tags.join(", ")}
                </DropdownMenuLabel>
                {BULK_ACTIONS.map((a) => (
                    <DropdownMenuItem key={a.label} onSelect={() => load.mutate(a)}>
                        <a.Icon />
                        {a.label}
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
