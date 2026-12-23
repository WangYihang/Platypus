import { useTranslation } from "react-i18next";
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
import AIAgentsTab from "./account/agents/AIAgentsTab";
import CheckboxLabel from "@/components/CheckboxLabel";

// Account is the home of *user-level, server-side* settings:
//
//   • Identity   — read-only username / role / id card
//   • Password   — change-password form (ends other sessions; can also
//                  revoke the caller's PATs)
//   • Tokens     — manage user-self PATs (`pat_*`)
//   • AI agents  — the tokens AI agents connect with over MCP
//
// The tab is in the address: /account/tokens.
//
// Distinct from /preferences (browser-local).
const passwordSchema = z
    .object({
        old_password: z.string().min(1, "current password is required"),
        new_password: z.string().min(8, "Min 8 chars"),
        confirm: z.string().min(1, "required"),
        revoke_tokens: z.boolean(),
    })
    .refine((v) => v.confirm === v.new_password, {
        path: ["confirm"],
        message: "passwords do not match",
    });
type PasswordFormValues = z.infer<typeof passwordSchema>;

export default function Account() {
    const user = getSessionUser();
    const navigate = useNavigate();
    const { tab = "identity" } = useParams();
    const { t: tc } = useTranslation("common");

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
            toast.success("Password updated — please log in again");
            void navigate("/login", { replace: true });
        } catch (e) {
            if (e instanceof InvalidCredentialsError) {
                pwForm.setError("old_password", { message: tc("errors.wrongCurrentPassword") });
                return;
            }
            toast.error(`change password: ${humanizeError(e)}`);
        }
    }

    return (
        <PageShell
            title="Account"
            subtitle={user ? `Signed in as ${user.username}` : "Account"}
        >
            <div className={tab === "ai-agents" ? undefined : "max-w-180"}>
                <Tabs value={tab} onValueChange={(v) => void navigate(`/account/${v}`)}>
                    <TabsList data-testid="account-tabs" className="mb-4">
                        <TabsTrigger value="identity">Identity</TabsTrigger>
                        <TabsTrigger value="password">Password</TabsTrigger>
                        <TabsTrigger value="tokens">Tokens</TabsTrigger>
                        <TabsTrigger value="ai-agents">AI agents</TabsTrigger>
                    </TabsList>

                    <TabsContent value="identity" className="space-y-4">
                        {user && (
                            <Card header="Identity">
                                <DataList
                                    items={[
                                        { label: "Username", value: <Mono>{user.username}</Mono> },
                                        { label: "Role", value: user.role },
                                        { label: "ID", value: <Mono>{user.id}</Mono> },
                                    ]}
                                />
                            </Card>
                        )}
                    </TabsContent>

                    <TabsContent value="password" className="space-y-4">
                        <Card header="Change password">
                            <p className="mb-4 text-sm text-text-secondary">
                                Updating your password ends your sessions on other
                                devices. Personal access tokens keep working unless you
                                also revoke them below.
                            </p>
                            <Form {...pwForm}>
                                <form
                                    onSubmit={pwForm.handleSubmit(handlePasswordChange)}
                                    className="space-y-4"
                                >
                                    <FormRow
                                        control={pwForm.control}
                                        name="old_password"
                                        label="Current password"
                                    >
                                        {(field) => <Input type="password" autoFocus {...field} />}
                                    </FormRow>
                                    <FormRow
                                        control={pwForm.control}
                                        name="new_password"
                                        label="New password"
                                        description="Min 8 characters."
                                    >
                                        {(field) => <Input type="password" {...field} />}
                                    </FormRow>
                                    <FormRow
                                        control={pwForm.control}
                                        name="confirm"
                                        label="Confirm new password"
                                    >
                                        {(field) => <Input type="password" {...field} />}
                                    </FormRow>
                                    <CheckboxLabel
                                        checked={revokeTokens}
                                        onChange={(v) => pwForm.setValue("revoke_tokens", v)}
                                    >
                                        Also revoke my personal access tokens
                                    </CheckboxLabel>
                                    <div className="flex justify-end">
                                        <Button
                                            type="submit"
                                            loading={pwForm.formState.isSubmitting}
                                        >
                                            Update password
                                        </Button>
                                    </div>
                                </form>
                            </Form>
                        </Card>
                    </TabsContent>

                    <TabsContent value="tokens" className="space-y-4">
                        <AccountTokensTab />
                    </TabsContent>

                    <TabsContent value="ai-agents" className="space-y-4">
                        <AIAgentsTab />
                    </TabsContent>
                </Tabs>
            </div>
        </PageShell>
    );
}
