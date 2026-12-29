import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type Session, endSession, listTerminalSignIns } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";

// TerminalSignIns lists where platypus-cli is signed in for the open terminals
// of the user, and ends one. Without any it shows nothing.
export default function TerminalSignIns() {
    const t = useT();
    const [ending, setEnding] = useState<Session | null>(null);
    // The focus comes back from the terminal in which the code was used.
    const list = useQuery({ queryKey: qk.sessions(), queryFn: listTerminalSignIns });
    const columns = useMemo(() => signInColumns(t, setEnding), [t]);
    if (!list.error && !list.data?.length) return null;

    async function end() {
        if (!ending) return;
        await endSession(ending.token_id);
        toast.success(t("account:cli.terminals.ended"));
        void list.refetch();
    }
    return (
        <section className="grid gap-2">
            <h2 className="text-sm font-medium">{t("account:cli.terminals.list")}</h2>
            <p className="text-sm text-text-secondary">{t("account:cli.terminals.about")}</p>
            <DataTable<Session>
                mode="complete"
                bare
                id="terminal-sign-ins"
                noun="session"
                state={FIXED_TABLE}
                columns={columns}
                rows={list.data}
                error={list.error}
                refetch={() => void list.refetch()}
                rowID={(s) => s.token_id}
                empty={null}
            />
            <ConfirmDialog
                open={ending !== null}
                onOpenChange={(open) => !open && setEnding(null)}
                title={t("account:cli.terminals.end.title")}
                description={<Trans k="account:cli.terminals.end.description" parts={{ name: <Mono>{ending?.name}</Mono> }} />}
                confirmLabel={t("account:cli.terminals.end.confirm")}
                destructive
                onConfirm={end}
            />
        </section>
    );
}

const signInColumns = (t: T, end: (session: Session) => void): CompleteColumn<Session>[] => [
    { id: "name", header: t("common:labels.name"), primary: true, cell: (s) => s.name },
    {
        id: "last_used",
        header: t("account:tokens.lastUsed"),
        phone: "left",
        className: "text-text-secondary",
        cell: (s) => (
            // As high as a row of the access tokens.
            <div className="py-0.5">
                <RelativeTime value={s.last_used_at ?? s.created_at} />
                {s.last_used_ip && <div className="font-mono text-xs">{s.last_used_ip}</div>}
            </div>
        ),
    },
    {
        id: "expires",
        header: t("account:tokens.expires"),
        phone: "right",
        className: "text-text-secondary",
        cell: (s) => <RelativeTime value={s.idle_expires_at < s.expires_at ? s.idle_expires_at : s.expires_at} />,
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "beside",
        cell: (s) => (
            <Button
                variant="ghost"
                size="icon-sm"
                className="text-danger hover:text-danger"
                onClick={() => end(s)}
                aria-label={t("account:cli.terminals.end.one", { name: s.name ?? "" })}
            >
                <Trash2 />
            </Button>
        ),
    },
];
