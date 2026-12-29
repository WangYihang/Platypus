import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import ConfirmIdentity from "@/components/ConfirmIdentity";
import { ChoiceGroup } from "@/components/ChoiceCard";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import PageShell from "@/components/PageShell";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";
import { type IssueAccountPATResponse, type MCPInfo, getMCPInfo, issueAccountPAT } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { addressForClients } from "@/lib/clientSetup";

import AccessStep from "./AccessStep";
import { AGENTS_PATH, presetChoices } from "./access";
import { CLIENTS, addressProblem, hostedProblem } from "./clients";
import Configuration from "./Configuration";
import { locale, type T, useT } from "@/i18n";

const DAY = 24 * 60 * 60;

// ConnectAgentPage connects an AI agent: which client, what it may do,
// and the configuration to copy.
export default function ConnectAgentPage() {
    const t = useT();
    const info = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo });
    return (
        <PageShell
            back={{ to: AGENTS_PATH, label: t("layout:user.agents") }}
            title={t("account:agents.connect.title")}
            subtitle={t("account:agents.connect.subtitle")}
        >
            <div className="grid max-w-180 gap-8">
                {!info.data ? (
                    <StateView
                        state="loading"
                        what={t("account:agents.server.what")}
                        error={info.error}
                        onRetry={info.refetch}
                    />
                ) : info.data.enabled ? (
                    <ConnectForm info={info.data} />
                ) : (
                    <Alert title={t("account:agents.connect.off")}>
                        {t("account:agents.connect.offWhy")}
                    </Alert>
                )}
            </div>
            <ConfirmIdentity />
        </PageShell>
    );
}

function ConnectForm({ info }: { info: MCPInfo }) {
    const t = useT();
    const queryClient = useQueryClient();
    const server = addressForClients(info);
    const [clientID, setClientID] = useState(CLIENTS[0].id);
    const [scopes, setScopes] = useState<readonly string[]>(() => presetChoices(info)[0]?.scopes ?? []);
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
            <Section title={t("account:agents.connect.step1")}>
                <ChoiceGroup
                    label={t("account:agents.connect.client")}
                    className="sm:grid-cols-2"
                    value={clientID}
                    onChange={setClientID}
                    choices={CLIENTS.map((c) => {
                        const blocked = c.hosted ? hostedProblem(server, !!info.ca_pem) : undefined;
                        return { value: c.id, title: c.label, disabled: !!blocked, children: blocked ?? t(c.hint) };
                    })}
                />
            </Section>
            <Section title={t("account:agents.connect.step2")}>
                <AccessStep info={info} scopes={scopes} onChange={setScopes} />
                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                    <Field label={t("account:agents.connect.ends")} hint={t("account:agents.connect.endsHint")}>
                        <OptionSelect value={days} onChange={setDays} options={EXPIRY.map((days) => expiryOption(t, days))} />
                    </Field>
                    <Field label={t("common:labels.name")} hint={t("account:agents.connect.nameHint")}>
                        <Input value={name} maxLength={NAME_MAX} placeholder={client.label} onChange={(e) => setName(e.target.value)} />
                    </Field>
                </div>
            </Section>
            <Section title={t("account:agents.connect.step3")}>
                <p className="mb-3 text-sm text-text-secondary">
                    {t("account:agents.connect.makes")}
                </p>
                <InlineError error={error} className="mb-3" />
                <Button onClick={() => void create()} loading={busy} disabled={scopes.length === 0}>
                    {t("account:agents.connect.create")}
                </Button>
            </Section>
        </>
    );
}

const EXPIRY = [7, 30, 90, 365];

function expiryOption(t: T, days: number) {
    const date = new Date(Date.now() + days * DAY * 1000);
    const until = date.toLocaleDateString(locale("en"), { dateStyle: "long" });
    return { value: String(days), label: t("account:agents.connect.days", { days, date: until }) };
}
