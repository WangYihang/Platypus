import { useState } from "react";
import { MoreHorizontal } from "lucide-react";

import ConfirmDialog from "@/components/ConfirmDialog";
import GatedButton from "@/components/GatedButton";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Acting } from "@/lib/api";
import { useHostContext } from "@/pages/host/HostContext";
import { OthersAtWork } from "@/pages/host/work/later";
import { useT } from "@/i18n";

/** Something a plugin can do to a row of its list. */
export interface RowAction<Row> {
    id: Acting["action"];
    label: string;
    /** The RPC of the plugin to call. */
    method: string;
    args: (row: Row) => object;
    /** Asks first, and says this, what comes of it. */
    confirm?: string;
    danger?: boolean;
}

interface Props<Row> {
    row: Row;
    name: string;
    actions: readonly RowAction<Row>[];
    /** Why the caller may not do any of it. */
    why?: string;
    /** Something is being done to it. */
    busy: boolean;
    run: (action: RowAction<Row>, row: Row) => void;
}

function OthersHere() {
    const { host } = useHostContext();
    return <OthersAtWork projectID={host.project_id} hostIDs={[host.id]} />;
}

// RowActions is the menu at the end of a row.
export default function RowActions<Row>({ row, name, actions, why, busy, run }: Props<Row>) {
    const t = useT();
    const [asking, setAsking] = useState<RowAction<Row> | null>(null);
    if (why) {
        return (
            <GatedButton why={why} variant="ghost" size="icon-sm" aria-label={t("system:shared.actions.for", { name })}>
                <MoreHorizontal />
            </GatedButton>
        );
    }
    return (
        <>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="icon-sm" loading={busy} aria-label={t("system:shared.actions.for", { name })}>
                        <MoreHorizontal />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                    {actions.map((a) => (
                        <DropdownMenuItem
                            key={a.id}
                            onSelect={() => {
                                if (a.confirm) setAsking(a);
                                else run(a, row);
                            }}
                            variant={a.danger ? "destructive" : "default"}
                        >
                            {a.label}
                        </DropdownMenuItem>
                    ))}
                </DropdownMenuContent>
            </DropdownMenu>
            {asking && (
                <ConfirmDialog
                    open
                    onOpenChange={(open) => !open && setAsking(null)}
                    title={t("system:shared.actions.ask", { action: asking.label, name })}
                    description={asking.confirm}
                    confirmLabel={asking.label}
                    destructive={asking.danger}
                    onConfirm={() => run(asking, row)}
                >
                    <OthersHere />
                </ConfirmDialog>
            )}
        </>
    );
}
