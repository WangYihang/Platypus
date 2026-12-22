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

// AIAgentsTab is the user's AI agents: the tokens made for one, or used by
// one over MCP.
export default function AIAgentsTab() {
    const { projects } = useShell();
    const [includeRevoked, setIncludeRevoked] = useState(false);
    const [pendingRevoke, setPendingRevoke] = useState<AccountPAT | null>(null);
    const info = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo });
    const tokens = useQuery({
        queryKey: qk.accountPATs(includeRevoked),
        queryFn: () => listAccountPATs(includeRevoked),
    });
    const agents = useMemo(() => tokens.data?.filter((t) => t.mcp_client !== undefined), [tokens.data]);
    const columns = useMemo(
        () => agentColumns({ info: info.data, projects, revoke: setPendingRevoke }),
        [info.data, projects],
    );
    const off = info.data?.enabled === false;
    const connect = !off && (
        <Button asChild size="sm">
            <Link to={`${AGENTS_PATH}/connect`}>
                <Plus />
                Connect an AI agent
            </Link>
        </Button>
    );

    return (
        <>
            <p className="max-w-180 text-sm text-text-secondary">
                An AI agent such as Claude Code can look at your hosts for you, and run commands if you allow it. It
                acts as you, with the access you choose, and everything it does is in the activity log. The connection
                uses MCP, the Model Context Protocol.{" "}
                <a href={MCP_DOCS_URL} target="_blank" rel="noopener noreferrer">
                    Guide
                </a>
            </p>
            <InlineError error={info.error} what="Could not load what the server allows" onRetry={info.refetch} />
            <Toolbar onRefresh={() => void tokens.refetch()} refreshing={tokens.isFetching} actions={connect}>
                <CheckboxLabel checked={includeRevoked} onChange={setIncludeRevoked}>
                    Show revoked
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
                rowID={(t) => t.token_id}
                empty={
                    <StateView
                        state="empty"
                        icon={<Bot />}
                        title="No AI agents connected"
                        description={
                            off
                                ? "MCP is off on this server."
                                : "Choose your client and what it may do, and copy the configuration."
                        }
                    />
                }
            />
            {info.data && (
                <Section title="What this server allows">
                    <ServerAllows info={info.data} />
                </Section>
            )}
            <ConfirmDialog
                open={pendingRevoke !== null}
                onOpenChange={(o) => !o && setPendingRevoke(null)}
                title="Revoke this AI agent?"
                description={
                    <>
                        <Mono>{pendingRevoke?.name}</Mono> loses access at once. To use it again, connect it anew.
                    </>
                }
                confirmLabel="Revoke"
                destructive
                onConfirm={async () => {
                    if (!pendingRevoke) return;
                    await revokeAccountPAT(pendingRevoke.token_id);
                    toast.success("AI agent revoked");
                    void tokens.refetch();
                }}
            />
        </>
    );
}
