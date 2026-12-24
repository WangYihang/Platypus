import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";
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
    listAccountPATs,
    revokeAccountPAT,
} from "../../lib/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

import { endsSoon } from "./tokens/endsSoon";
import TokenReach from "./tokens/TokenReach";
import { NEW_TOKEN_PATH, tokenPath } from "./tokens/paths";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import CheckboxLabel from "@/components/CheckboxLabel";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

export default function AccountTokensTab() {
    const t = useT();
    const [includeRevoked, setIncludeRevoked] = useState(false);
    const [pendingRevoke, setPendingRevoke] = useState<AccountPAT | null>(null);

    const tokens = useQuery({
        queryKey: qk.accountPATs(includeRevoked),
        queryFn: () => listAccountPATs(includeRevoked),
        refetchOnWindowFocus: false,
    });
    const refresh = () => void tokens.refetch();
    const columns = useMemo(() => tokenColumns(t, setPendingRevoke), [t]);

    async function confirmRevoke() {
        if (!pendingRevoke) return;
        await revokeAccountPAT(pendingRevoke.token_id);
        toast.success(t("account:tokens.revoked"));
        refresh();
    }

    return (
        <>
            <p className="text-sm text-text-secondary">
                <Trans
                    k="account:tokens.intro"
                    parts={{
                        mono: <Mono />,
                        // The content comes from the text.
                        // oxlint-disable-next-line jsx-a11y/anchor-has-content
                        guide: <a href={MCP_DOCS_URL} target="_blank" rel="noopener noreferrer" />,
                    }}
                />
            </p>
            <Toolbar
                actions={
                    <Button asChild size="sm">
                        <Link to={NEW_TOKEN_PATH}>
                            <Plus className="size-3.5" />
                            {t("account:tokens.issue")}
                        </Link>
                    </Button>
                }
            >
                <CheckboxLabel checked={includeRevoked} onChange={setIncludeRevoked}>
                    {t("account:tokens.showRevoked")}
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
                rowID={(pat) => pat.token_id}
                empty={
                    <StateView
                        state="empty"
                        icon={<KeyRound />}
                        title={t("account:tokens.none")}
                        description={t("account:tokens.noneHint")}
                    />
                }
            />

            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title={t("account:tokens.revoke.title")}
                description={
                    <Trans k="account:tokens.revoke.description" parts={{ name: <Mono>{pendingRevoke?.name}</Mono> }} />
                }
                confirmLabel={t("common:actions.revoke")}
                destructive
                onConfirm={confirmRevoke}
            />
        </>
    );
}

const tokenColumns = (t: T, revoke: (token: AccountPAT) => void): CompleteColumn<AccountPAT>[] => [
    {
        id: "name",
        header: t("common:labels.name"),
        primary: true,
        cell: (pat) => (
            <>
                {isOver(pat) ? (
                    pat.name
                ) : (
                    <Link to={tokenPath(pat.token_id)} aria-label={t("account:tokens.edit.one", { name: pat.name })} className="hover:underline">
                        {pat.name}
                    </Link>
                )}
                {pat.description && <div className="text-xs font-normal text-text-secondary">{pat.description}</div>}
                {pat.old_secret && (
                    <div className="text-xs font-normal text-text-secondary">
                        <Trans k="account:tokens.secret.old" parts={{ time: <RelativeTime value={pat.old_secret.until} /> }} />
                    </div>
                )}
            </>
        ),
    },
    {
        id: "scopes",
        header: t("account:tokens.scopes"),
        phone: "below",
        className: "text-xs whitespace-normal text-text-secondary",
        cell: (pat) => (
            <>
                <span className="font-mono">{pat.scopes.join(" ")}</span>
                {!pat.scopes_enforced && <div>{t(pat.scopes.length ? "account:tokens.older" : "account:tokens.olderAll")}</div>}
            </>
        ),
    },
    {
        id: "projects",
        header: t("account:tokens.projects"),
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        cell: (pat) => <TokenReach token={pat} />,
    },
    {
        id: "last_used",
        header: t("account:tokens.lastUsed"),
        phone: "left",
        className: "text-text-secondary",
        cell: (pat) =>
            pat.last_used_at ? (
                <>
                    <RelativeTime value={pat.last_used_at} />
                    {pat.last_used_ip && <div className="font-mono text-xs">{pat.last_used_ip}</div>}
                </>
            ) : (
                t("account:tokens.never")
            ),
    },
    {
        id: "expires",
        header: t("account:tokens.expires"),
        phone: "right",
        className: "text-text-secondary",
        cell: (pat) =>
            pat.revoked ? (
                <Badge>{t("account:tokens.isRevoked")}</Badge>
            ) : (
                <span className={endsSoon(pat.expires_at) ? "text-warning" : undefined}>
                    <RelativeTime value={pat.expires_at} />
                </span>
            ),
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "beside",
        cell: (pat) =>
            !pat.revoked && (
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    onClick={() => revoke(pat)}
                    aria-label={t("account:tokens.revoke.one", { name: pat.name })}
                >
                    <Trash2 />
                </Button>
            ),
    },
];

// A revoked or expired token cannot be changed.
const isOver = (pat: AccountPAT) => pat.revoked || Date.parse(pat.expires_at) <= Date.now();
