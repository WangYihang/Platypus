import { useState } from "react";
import { MoreHorizontal } from "lucide-react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import GatedButton from "@/components/GatedButton";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { humanizeError } from "@/lib/humanizeError";
import { useHostContext } from "@/pages/host/HostContext";
import { OthersAtWork } from "@/pages/host/work/later";
import { useT } from "@/i18n";

/** Something a plugin can do to a row of its list. */
export interface RowAction<Row> {
    id: string;
    label: string;
    /** The RPC of the plugin to call. */
    method: string;
    args: (row: Row) => object;
    /** Asks this first. */
    confirm?: (row: Row) => string;
    danger?: boolean;
}

interface Props<Row> {
    row: Row;
    name: string;
    actions: readonly RowAction<Row>[];
    /** Why the caller may not do any of it. */
    why?: string;
    run: (action: RowAction<Row>, row: Row) => Promise<void>;
}

function OthersHere() {
    const { host } = useHostContext();
    return <OthersAtWork projectID={host.project_id} hostIDs={[host.id]} />;
}

// RowActions is the menu at the end of a row.
export default function RowActions<Row>({ row, name, actions, why, run }: Props<Row>) {
    const t = useT();
    const [asking, setAsking] = useState<RowAction<Row> | null>(null);
    const [busy, setBusy] = useState(false);
    const start = async (action: RowAction<Row>) => {
        setBusy(true);
        try {
            await run(action, row);
        } finally {
            setBusy(false);
        }
        toast.success(t("system:shared.actions.done", { action: action.label, name }));
    };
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
                                else start(a).catch((e) => toast.error(`${name}: ${humanizeError(e)}`));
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
                    title={asking.label}
                    description={asking.confirm?.(row)}
                    confirmLabel={asking.label}
                    destructive={asking.danger}
                    onConfirm={() => start(asking)}
                >
                    <OthersHere />
                </ConfirmDialog>
            )}
        </>
    );
}
