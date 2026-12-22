import { useCallback, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import Card from "../../components/Card";
import Mono from "../../components/Mono";
import RefreshButton from "../../components/RefreshButton";
import Toolbar from "../../components/Toolbar";
import { font, palette, space } from "../../layout/theme";
import { MCP_DOCS_URL } from "../../lib/docsLinks";
import { qk } from "../../lib/queryKeys";
import { fromNow } from "../../lib/time";
import {
    type AccountPAT,
    type IssueAccountPATResponse,
    listAccountPATs,
    revokeAccountPAT,
} from "../../lib/api";
import { Button } from "@/components/ui/button";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";

import IssueAccountPATDialog from "./IssueAccountPATDialog";
import IssuedAccountPATDialog from "./IssuedAccountPATDialog";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import CheckboxLabel from "@/components/CheckboxLabel";

export default function AccountTokensTab() {
    const [includeRevoked, setIncludeRevoked] = useState(false);
    const [issueOpen, setIssueOpen] = useState(false);
    const [lastIssued, setLastIssued] = useState<IssueAccountPATResponse | null>(null);
    const [pendingRevoke, setPendingRevoke] = useState<AccountPAT | null>(null);

    // useQuery rather than a useCallback fetch driven by an effect:
    // that pairing was a hand-rolled version of exactly this, down to
    // the loading flag and the try/catch/finally, and it re-fetched on
    // every identity change of the callback rather than on a change of
    // what it fetches.
    const tokens = useQuery({
        queryKey: qk.accountPATs(includeRevoked),
        queryFn: () => listAccountPATs(includeRevoked),
        refetchOnWindowFocus: false,
    });
    const rows = tokens.data ?? null;
    const loading = tokens.isFetching;
    const error = tokens.error;
    const refresh = useCallback(() => {
        void tokens.refetch();
    }, [tokens]);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeAccountPAT(pendingRevoke.token_id);
        toast.success("Token revoked");
        refresh();
    }

    return (
        <>
            <p
                style={{
                    color: palette.textSecondary,
                    fontSize: font.size.sm,
                    lineHeight: 1.5,
                    marginTop: 0,
                    marginBottom: space[3],
                }}
            >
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
                left={
                    <CheckboxLabel checked={includeRevoked} onChange={setIncludeRevoked}>
                        Show revoked
                    </CheckboxLabel>
                }
                right={
                    <>
                        <RefreshButton loading={loading} onClick={refresh} />
                        <Button size="sm" onClick={() => setIssueOpen(true)}>
                            <Plus className="size-3.5" />
                            Issue token
                        </Button>
                    </>
                }
            />
            {rows && <InlineError error={error} onRetry={refresh} />}
            <Card flush>
                {rows === null ? (
                    <StateView state="loading" what="tokens" error={error} onRetry={refresh} />
                ) : rows.length === 0 ? (
                    <StateView state="empty"
                        icon={<KeyRound className="size-7" />}
                        title="No personal access tokens"
                        description="Tokens you issue will appear here. The plaintext shows once at creation — copy it then."
                    />
                ) : (
                    <PATTable rows={rows} onRevoke={(r) => setPendingRevoke(r)} />
                )}
            </Card>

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

function PATTable({
    rows,
    onRevoke,
}: {
    rows: AccountPAT[];
    onRevoke: (r: AccountPAT) => void;
}) {
    return (
        <Table>
            <TableHeader>
                <TableRow>
                    <TableHead className="w-[180px]">Name</TableHead>
                    <TableHead>Scopes</TableHead>
                    <TableHead className="w-[140px]">Last used</TableHead>
                    <TableHead className="w-[140px]">Expires</TableHead>
                    <TableHead className="w-[60px]" />
                </TableRow>
            </TableHeader>
            <TableBody>
                {rows.map((r) => (
                    <TableRow key={r.token_id} style={{ opacity: r.revoked ? 0.55 : 1 }}>
                        <TableCell>
                            <div style={{ fontWeight: 500 }}>{r.name}</div>
                            {r.description && (
                                <div
                                    style={{
                                        color: palette.textMuted,
                                        fontSize: font.size.xs,
                                    }}
                                >
                                    {r.description}
                                </div>
                            )}
                        </TableCell>
                        <TableCell>
                            <span
                                style={{
                                    fontFamily: font.mono,
                                    fontSize: font.size.xs,
                                    color: palette.textSecondary,
                                }}
                            >
                                {r.scopes.join(" ")}
                            </span>
                        </TableCell>
                        <TableCell>
                            {r.last_used_at ? (
                                fromNow(r.last_used_at)
                            ) : (
                                <span className="text-text-muted">never</span>
                            )}
                        </TableCell>
                        <TableCell>
                            {r.revoked ? "revoked" : fromNow(r.expires_at)}
                        </TableCell>
                        <TableCell>
                            {!r.revoked && (
                                <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-danger hover:text-danger"
                                    onClick={() => onRevoke(r)}
                                    aria-label={`Revoke ${r.name}`}
                                >
                                    <Trash2 className="size-3.5" />
                                </Button>
                            )}
                        </TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    );
}
