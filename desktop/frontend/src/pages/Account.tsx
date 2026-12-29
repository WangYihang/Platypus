import { Suspense } from "react";

import { edition } from "@edition/index";
import { useNavigate, useParams } from "react-router-dom";

import Card from "../components/Card";
import DataList from "../components/DataList";
import ConfirmIdentity from "../components/ConfirmIdentity";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import { getSessionUser } from "../lib/auth";

import { lazyPart } from "@/components/lazyPart";
import StateView from "@/components/StateView";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { translated, useT, withTexts } from "@/i18n";

import PasswordCard from "./account/signIn/PasswordCard";
import PasskeyCard from "./account/signIn/PasskeyCard";
import SecondFactorCard from "./account/signIn/SecondFactorCard";

// The tabs with tables, which the page does not open with.
const AccountTokensTab = lazyPart(withTexts(() => import("./account/AccountTokensTab"), "account"));
const AIAgentsTab = lazyPart(withTexts(() => import("./account/agents/AIAgentsTab"), "account"));
const CommandLineTab = lazyPart(withTexts(() => import("./account/CommandLineTab"), "account"));

// Account has what the server keeps about the user: identity, sign-in, tokens (pat_…), those
// of AI agents, and the sign-in of platypus-cli. The tab is in the address. What the browser keeps is in /preferences.
export default function Account() {
    const user = getSessionUser();
    const navigate = useNavigate();
    const { tab: named = "identity" } = useParams();
    // Its name before there was a second factor.
    const tab = named === "password" ? "sign-in" : named;
    const t = useT();

    return (
        <PageShell
            title={t("layout:user.account")}
            subtitle={user ? t("account:signedInAs", { user: user.username }) : t("layout:user.account")}
        >
            <div className={tab === "ai-agents" ? undefined : "max-w-180"}>
                <Tabs value={tab} onValueChange={(v) => void navigate(`/account/${v}`)}>
                    <TabsList data-testid="account-tabs" className="mb-4">
                        <TabsTrigger value="identity">{t("account:identity")}</TabsTrigger>
                        <TabsTrigger value="sign-in">{t("account:signIn")}</TabsTrigger>
                        <TabsTrigger value="tokens">{t("account:tokens.title")}</TabsTrigger>
                        <TabsTrigger value="cli">{t("layout:user.cli")}</TabsTrigger>
                        <TabsTrigger value="ai-agents">{t("layout:user.agents")}</TabsTrigger>
                    </TabsList>

                    <TabsContent value="identity" className="space-y-4">
                        {user && (
                            <Card header={t("account:identity")}>
                                <DataList
                                    items={[
                                        { label: t("common:labels.username"), value: <Mono>{user.username}</Mono> },
                                        { label: t("common:labels.role"), value: translated("common:roles", user.role, user.role) },
                                        { label: "ID", value: <Mono>{user.id}</Mono> },
                                    ]}
                                />
                            </Card>
                        )}
                    </TabsContent>

                    <TabsContent value="sign-in" className="space-y-4">
                        {edition.AccountCards && <edition.AccountCards />}
                        <PasskeyCard />
                        <SecondFactorCard />
                        {edition.OwnPassword ? <edition.OwnPassword><PasswordCard /></edition.OwnPassword> : <PasswordCard />}
                    </TabsContent>

                    <TabsContent value="tokens" className="space-y-4">
                        <Suspense fallback={<StateView state="loading" />}>
                            <AccountTokensTab />
                        </Suspense>
                    </TabsContent>

                    <TabsContent value="cli" className="space-y-4">
                        <Suspense fallback={<StateView state="loading" />}>
                            <CommandLineTab />
                        </Suspense>
                    </TabsContent>

                    <TabsContent value="ai-agents" className="space-y-4">
                        <Suspense fallback={<StateView state="loading" />}>
                            <AIAgentsTab />
                        </Suspense>
                    </TabsContent>
                </Tabs>
                <ConfirmIdentity />
            </div>
        </PageShell>
    );
}
