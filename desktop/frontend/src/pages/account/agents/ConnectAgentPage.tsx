import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ChoiceCard from "@/components/ChoiceCard";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import PageShell from "@/components/PageShell";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type IssueAccountPATResponse, type MCPInfo, getMCPInfo, issueAccountPAT } from "@/lib/api";
import { getSession } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";
import { defaultServerURL } from "@/lib/servers";

import AccessStep from "./AccessStep";
import { AGENTS_PATH, presetChoices } from "./access";
import { CLIENTS, addressProblem, hostedProblem } from "./clients";
import Configuration from "./Configuration";

const DAY = 24 * 60 * 60;

// ConnectAgentPage connects an AI agent: which client, what it may do,
// and the configuration to copy.
export default function ConnectAgentPage() {
    const info = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo });
    return (
        <PageShell
            back={{ to: AGENTS_PATH, label: "AI agents" }}
            title="Connect an AI agent"
            subtitle="It can then look at your hosts, acting as you with the access you choose."
        >
            <div className="grid max-w-180 gap-8">
                {!info.data ? (
                    <StateView
                        state="loading"
                        what="what the server allows"
                        error={info.error}
                        onRetry={info.refetch}
                    />
                ) : info.data.enabled ? (
                    <ConnectForm info={info.data} />
                ) : (
                    <Alert title="AI agents cannot connect to this server">
                        Whoever runs it has turned MCP off with --mcp-enabled=false.
                    </Alert>
                )}
            </div>
        </PageShell>
    );
}

function ConnectForm({ info }: { info: MCPInfo }) {
    const queryClient = useQueryClient();
    const server = (info.url || getSession()?.serverURL || defaultServerURL()).replace(/\/+$/, "");
    const [clientID, setClientID] = useState(CLIENTS[0].id);
    const [scopes, setScopes] = useState<readonly string[]>(() => presetChoices(info)[0].scopes);
    const [days, setDays] = useState("90");
    const [name, setName] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    // The secret is in this state only, and gone with the page.
    const [issued, setIssued] = useState<IssueAccountPATResponse | null>(null);
    const client = CLIENTS.find((c) => c.id === clientID) ?? CLIENTS[0];
    const problem = addressProblem(server);

    async function create() {
        setBusy(true);
        setError(null);
        try {
            setIssued(
                await issueAccountPAT({
                    name: name.trim() || client.label,
                    scopes: [...scopes],
                    ttl_seconds: Number(days) * DAY,
                    mcp: true,
                }),
            );
            void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    if (issued) {
        return <Configuration client={client} server={server} issued={issued} info={info} />;
    }
    return (
        <>
            {problem && <Alert tone="warning">{problem}</Alert>}
            <Section title="1. Your client">
                <div className="grid gap-2 sm:grid-cols-2">
                    {CLIENTS.map((c) => {
                        const blocked = c.hosted ? hostedProblem(server, !!info.ca_pem) : undefined;
                        return (
                            <ChoiceCard
                                key={c.id}
                                title={c.label}
                                selected={c.id === clientID}
                                disabled={!!blocked}
                                onClick={() => setClientID(c.id)}
                            >
                                {blocked ?? c.hint}
                            </ChoiceCard>
                        );
                    })}
                </div>
            </Section>
            <Section title="2. What it may do">
                <AccessStep info={info} scopes={scopes} onChange={setScopes} />
                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                    <Field label="Access ends after" hint="You can revoke it at any time.">
                        <OptionSelect value={days} onChange={setDays} options={EXPIRY.map(expiryOption)} />
                    </Field>
                    <Field label="Name" hint="To tell your agents apart, for example by computer.">
                        <Input value={name} placeholder={client.label} onChange={(e) => setName(e.target.value)} />
                    </Field>
                </div>
            </Section>
            <Section title="3. Copy the configuration">
                <p className="mb-3 text-sm text-text-secondary">
                    This makes an access token for the agent. It is shown once, on this page.
                </p>
                <InlineError error={error} className="mb-3" />
                <Button onClick={() => void create()} loading={busy} disabled={scopes.length === 0}>
                    Create the configuration
                </Button>
            </Section>
        </>
    );
}

const EXPIRY = [7, 30, 90, 365];

function expiryOption(days: number) {
    const date = new Date(Date.now() + days * DAY * 1000);
    return { value: String(days), label: `${days} days (${date.toLocaleDateString("en", { dateStyle: "long" })})` };
}
