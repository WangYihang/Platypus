import { useState } from "react";
import { ArrowUpCircle, Layers, Puzzle, Terminal } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Host } from "@/lib/api";

import BulkExecDialog from "./BulkExecDialog";
import BulkInstallPluginDialog from "./BulkInstallPluginDialog";
import BulkUpgradeDialog from "./BulkUpgradeDialog";
import { selectorLabel } from "./bulkTargets";

type Open = { kind: "exec" | "upgrade" | "install"; hosts: Host[]; selector: string; key: number };

// BulkActionsMenu acts on the hosts of a tag-filtered list (#502). It
// shows only while a tag filter is active and some host matches. Each
// action opens on a snapshot of the filtered hosts taken at that
// moment, so a list refresh does not change what the operator
// confirms.
export default function BulkActionsMenu({
    projectID,
    hosts,
    tags,
}: {
    projectID: string;
    /** The filtered host list. */
    hosts: readonly Host[] | null;
    /** The active tag filters. */
    tags: readonly string[];
}) {
    const [open, setOpen] = useState<Open | null>(null);
    const visible = tags.length > 0 && !!hosts && hosts.length > 0;
    // An open dialog stays up even if the list it was opened on no
    // longer matches anything.
    if (!visible && !open) return null;

    const start = (kind: Open["kind"]) =>
        setOpen({ kind, hosts: [...(hosts ?? [])], selector: selectorLabel(tags), key: Date.now() });
    const close = (o: boolean) => !o && setOpen(null);

    return (
        <>
            {visible && (
                <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                        <Button variant="outline" size="sm" data-testid="bulk-actions">
                            <Layers className="size-3.5" />
                            Bulk actions ({hosts.length})
                        </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start">
                        <DropdownMenuLabel className="text-xs">
                            {hosts.length} host{hosts.length === 1 ? "" : "s"} with {tags.join(", ")}
                        </DropdownMenuLabel>
                        <DropdownMenuItem onSelect={() => start("exec")}>
                            <Terminal className="size-3.5" />
                            Run command…
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => start("upgrade")}>
                            <ArrowUpCircle className="size-3.5" />
                            Upgrade agents…
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => start("install")}>
                            <Puzzle className="size-3.5" />
                            Install plugin…
                        </DropdownMenuItem>
                    </DropdownMenuContent>
                </DropdownMenu>
            )}
            {open?.kind === "exec" && (
                <BulkExecDialog
                    key={open.key}
                    projectID={projectID}
                    hosts={open.hosts}
                    selector={open.selector}
                    open
                    onOpenChange={close}
                />
            )}
            {open?.kind === "upgrade" && (
                <BulkUpgradeDialog
                    key={open.key}
                    projectID={projectID}
                    hosts={open.hosts}
                    selector={open.selector}
                    open
                    onOpenChange={close}
                />
            )}
            {open?.kind === "install" && (
                <BulkInstallPluginDialog
                    key={open.key}
                    projectID={projectID}
                    hosts={open.hosts}
                    selector={open.selector}
                    open
                    onOpenChange={close}
                />
            )}
        </>
    );
}
