import { t, translated, useT } from "@/i18n";
import { useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import Card from "../components/Card";
import DataList from "../components/DataList";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import { changePassword, getSessionUser, InvalidCredentialsError } from "../lib/auth";
import { humanizeError } from "../lib/humanizeError";

import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

import AccountTokensTab from "./account/AccountTokensTab";
import CommandLineTab from "./account/CommandLineTab";
import AIAgentsTab from "./account/agents/AIAgentsTab";
import CheckboxLabel from "@/components/CheckboxLabel";

// Account has what the server keeps about the user: identity, password, tokens (pat_…), those
// of AI agents, and the sign-in of platypus-cli. The tab is in the address. What the browser keeps is in /preferences.
const passwordSchema = z
    .object({
        old_password: z.string().min(1, { error: () => t("account:password.currentRequired") }),
        new_password: z.string().min(8, { error: () => t("common:password.min") }),
        confirm: z.string().min(1, { error: () => t("account:password.required") }),
        revoke_tokens: z.boolean(),
    })
    .refine((v) => v.confirm === v.new_password, {
        path: ["confirm"],
        error: () => t("account:password.mismatch"),
    });
type PasswordFormValues = z.infer<typeof passwordSchema>;

export default function Account() {
    const user = getSessionUser();
    const navigate = useNavigate();
    const { tab = "identity" } = useParams();
    const t = useT();

    const pwForm = useForm<PasswordFormValues>({
        resolver: zodResolver(passwordSchema),
        defaultValues: {
            old_password: "",
            new_password: "",
            confirm: "",
            revoke_tokens: false,
        },
    });
    const revokeTokens = useWatch({ control: pwForm.control, name: "revoke_tokens" });

    async function handlePasswordChange(v: PasswordFormValues) {
        try {
            await changePassword(v.old_password, v.new_password, v.revoke_tokens);
            toast.success(t("account:password.updated"));
            void navigate("/login", { replace: true });
        } catch (e) {
            if (e instanceof InvalidCredentialsError) {
                pwForm.setError("old_password", { message: t("common:errors.wrongCurrentPassword") });
                return;
            }
            toast.error(t("account:password.error", { error: humanizeError(e) }));
        }
    }

    return (
        <PageShell
            title={t("layout:user.account")}
            subtitle={user ? t("account:signedInAs", { user: user.username }) : t("layout:user.account")}
        >
            <div className={tab === "ai-agents" ? undefined : "max-w-180"}>
                <Tabs value={tab} onValueChange={(v) => void navigate(`/account/${v}`)}>
                    <TabsList data-testid="account-tabs" className="mb-4">
                        <TabsTrigger value="identity">{t("account:identity")}</TabsTrigger>
                        <TabsTrigger value="password">{t("common:labels.password")}</TabsTrigger>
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

                    <TabsContent value="password" className="space-y-4">
                        <Card header={t("account:password.title")}>
                            <p className="mb-4 text-sm text-text-secondary">
                                {t("account:password.note")}
                            </p>
                            <Form {...pwForm}>
                                <form
                                    onSubmit={pwForm.handleSubmit(handlePasswordChange)}
                                    className="space-y-4"
                                >
                                    <FormRow
                                        control={pwForm.control}
                                        name="old_password"
                                        label={t("account:password.current")}
                                    >
                                        {(field) => <Input type="password" autoFocus {...field} />}
                                    </FormRow>
                                    <FormRow
                                        control={pwForm.control}
                                        name="new_password"
                                        label={t("account:password.new")}
                                        description={t("common:password.hint")}
                                    >
                                        {(field) => <Input type="password" {...field} />}
                                    </FormRow>
                                    <FormRow
                                        control={pwForm.control}
                                        name="confirm"
                                        label={t("account:password.confirm")}
                                    >
                                        {(field) => <Input type="password" {...field} />}
                                    </FormRow>
                                    <CheckboxLabel
                                        checked={revokeTokens}
                                        onChange={(v) => pwForm.setValue("revoke_tokens", v)}
                                    >
                                        {t("account:password.revokeTokens")}
                                    </CheckboxLabel>
                                    <div className="flex justify-end">
                                        <Button
                                            type="submit"
                                            loading={pwForm.formState.isSubmitting}
                                        >
                                            {t("account:password.update")}
                                        </Button>
                                    </div>
                                </form>
                            </Form>
                        </Card>
                    </TabsContent>

                    <TabsContent value="tokens" className="space-y-4">
                        <AccountTokensTab />
                    </TabsContent>

                    <TabsContent value="cli" className="space-y-4">
                        <CommandLineTab />
                    </TabsContent>

                    <TabsContent value="ai-agents" className="space-y-4">
                        <AIAgentsTab />
                    </TabsContent>
                </Tabs>
            </div>
        </PageShell>
    );
}
