import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "../../components/Mono";
import Toolbar from "../../components/Toolbar";
import { MCP_DOCS_URL } from "../../lib/docsLinks";
import { qk } from "../../lib/queryKeys";
import { FIXED_TABLE } from "../../lib/useTableState";
import RelativeTime from "@/components/RelativeTime";
import {
    type AccountPAT,
    type IssueAccountPATResponse,
    listAccountPATs,
    revokeAccountPAT,
} from "../../lib/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

import IssueAccountPATDialog from "./IssueAccountPATDialog";
import IssuedAccountPATDialog from "./IssuedAccountPATDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import CheckboxLabel from "@/components/CheckboxLabel";

export default function AccountTokensTab() {
    const [includeRevoked, setIncludeRevoked] = useState(false);
    const [issueOpen, setIssueOpen] = useState(false);
    const [lastIssued, setLastIssued] = useState<IssueAccountPATResponse | null>(null);
    const [pendingRevoke, setPendingRevoke] = useState<AccountPAT | null>(null);

    const tokens = useQuery({
        queryKey: qk.accountPATs(includeRevoked),
        queryFn: () => listAccountPATs(includeRevoked),
        refetchOnWindowFocus: false,
    });
    const refresh = () => void tokens.refetch();
    const columns = useMemo(() => tokenColumns(setPendingRevoke), []);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeAccountPAT(pendingRevoke.token_id);
        toast.success("Token revoked");
        refresh();
    }

    return (
        <>
            <p className="text-sm text-text-secondary">
                Personal access tokens authenticate API requests as your user.
                Pass them as <Mono>Authorization: Bearer pat_…</Mono>. In each
                project, a token may do what its scopes name and your role
                there allows, over the API and MCP alike. Tokens also connect AI agents such as Claude Code to this server over
                MCP:{" "}
                <a href={MCP_DOCS_URL} target="_blank" rel="noopener noreferrer">
                    MCP setup guide
                </a>
                .
            </p>
            <Toolbar
                onRefresh={refresh}
                refreshing={tokens.isFetching}
                actions={
                    <Button size="sm" onClick={() => setIssueOpen(true)}>
                        <Plus className="size-3.5" />
                        Issue token
                    </Button>
                }
            >
                <CheckboxLabel checked={includeRevoked} onChange={setIncludeRevoked}>
                    Show revoked
                </CheckboxLabel>
            </Toolbar>
            <DataTable<AccountPAT>
                mode="complete"
                id="account-tokens"
                noun="token"
                state={FIXED_TABLE}
                columns={columns}
                rows={tokens.data}
                error={tokens.error}
                refetch={refresh}
                rowID={(t) => t.token_id}
                empty={
                    <StateView
                        state="empty"
                        icon={<KeyRound />}
                        title="No personal access tokens"
                        description="Tokens you issue will appear here. The plaintext shows once at creation — copy it then."
                    />
                }
            />

            <IssueAccountPATDialog
                open={issueOpen}
                onOpenChange={(o) => {
                    setIssueOpen(o);
                    if (!o) refresh();
                }}
                onIssued={(r) => {
                    setLastIssued(r);
                    setIssueOpen(false);
                    refresh();
                }}
            />
            <IssuedAccountPATDialog
                result={lastIssued}
                onClose={() => setLastIssued(null)}
            />

            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title="Revoke this token?"
                description={
                    <>
                        Anyone using <Mono>{pendingRevoke?.name}</Mono> will start getting 401s on the next
                        request.
                    </>
                }
                confirmLabel="Revoke"
                destructive
                onConfirm={confirmRevoke}
            />
        </>
    );
}

const tokenColumns = (revoke: (token: AccountPAT) => void): CompleteColumn<AccountPAT>[] => [
    {
        id: "name",
        header: "Name",
        primary: true,
        cell: (t) => (
            <>
                {t.name}
                {t.description && <div className="text-xs font-normal text-text-secondary">{t.description}</div>}
            </>
        ),
    },
    {
        id: "scopes",
        header: "Scopes",
        phone: "below",
        className: "font-mono text-xs whitespace-normal text-text-secondary",
        cell: (t) => t.scopes.join(" "),
    },
    {
        id: "last_used",
        header: "Last used",
        phone: "left",
        className: "text-text-secondary",
        cell: (t) => (t.last_used_at ? <RelativeTime value={t.last_used_at} /> : "Never"),
    },
    {
        id: "expires",
        header: "Expires",
        phone: "right",
        className: "text-text-secondary",
        cell: (t) => (t.revoked ? <Badge>revoked</Badge> : <RelativeTime value={t.expires_at} />),
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "beside",
        cell: (t) =>
            !t.revoked && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    onClick={() => revoke(t)}
                    aria-label={`Revoke ${t.name}`}
                >
                    <Trash2 />
                </Button>
            ),
    },
];
