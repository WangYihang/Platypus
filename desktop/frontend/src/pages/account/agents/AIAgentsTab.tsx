import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Bot, Plus } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable from "@/components/DataTable";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Button } from "@/components/ui/button";
import { useShell } from "@/layout/ProjectShell";
import { type AccountPAT, getMCPInfo, listAccountPATs, revokeAccountPAT } from "@/lib/api";
import { MCP_DOCS_URL } from "@/lib/docsLinks";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";

import { AGENTS_PATH } from "./access";
import { agentColumns } from "./agentColumns";
import ServerAllows from "./ServerAllows";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// AIAgentsTab is the user's AI agents: the tokens made for one, or used by
// one over MCP.
export default function AIAgentsTab() {
    const t = useT();
    const { projects } = useShell();
    const [includeRevoked, setIncludeRevoked] = useState(false);
    const [pendingRevoke, setPendingRevoke] = useState<AccountPAT | null>(null);
    const info = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo });
    const tokens = useQuery({
        queryKey: qk.accountPATs(includeRevoked),
        queryFn: () => listAccountPATs(includeRevoked),
    });
    const agents = useMemo(() => tokens.data?.filter((pat) => pat.mcp_client !== undefined), [tokens.data]);
    const columns = useMemo(
        () => agentColumns({ t, info: info.data, projects, revoke: setPendingRevoke }),
        [t, info.data, projects],
    );
    const off = info.data?.enabled === false;
    const connect = !off && (
        <Button asChild size="sm">
            <Link to={`${AGENTS_PATH}/connect`}>
                <Plus />
                {t("account:agents.connect.title")}
            </Link>
        </Button>
    );

    return (
        <>
            <p className="max-w-180 text-sm text-text-secondary">
                <Trans
                    k="account:agents.intro"
                    // oxlint-disable-next-line jsx-a11y/anchor-has-content
                    parts={{ guide: <a href={MCP_DOCS_URL} target="_blank" rel="noopener noreferrer" /> }}
                />
            </p>
            <InlineError error={info.error} what={t("account:agents.server.failed")} onRetry={info.refetch} />
            <Toolbar actions={connect}>
                <CheckboxLabel checked={includeRevoked} onChange={setIncludeRevoked}>
                    {t("account:tokens.showRevoked")}
                </CheckboxLabel>
            </Toolbar>
            <DataTable<AccountPAT>
                mode="complete"
                id="ai-agents"
                noun="AI agent"
                state={FIXED_TABLE}
                columns={columns}
                rows={agents}
                error={tokens.error}
                refetch={tokens.refetch}
                rowID={(pat) => pat.token_id}
                empty={
                    <StateView
                        state="empty"
                        icon={<Bot />}
                        title={t("account:agents.none")}
                        description={
                            off
                                ? t("account:agents.noneOff")
                                : t("account:agents.noneHint")
                        }
                    />
                }
            />
            {info.data && (
                <Section title={t("account:agents.server.title")}>
                    <ServerAllows info={info.data} />
                </Section>
            )}
            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title={t("account:agents.revoke.title")}
                description={
                    <Trans k="account:agents.revoke.description" parts={{ name: <Mono>{pendingRevoke?.name}</Mono> }} />
                }
                confirmLabel={t("common:actions.revoke")}
                destructive
                onConfirm={async () => {
                    if (!pendingRevoke) return;
                    await revokeAccountPAT(pendingRevoke.token_id);
                    toast.success(t("account:agents.revoke.done"));
                    void tokens.refetch();
                }}
            />
        </>
    );
}
