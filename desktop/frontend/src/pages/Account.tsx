import { Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import Card from "../components/Card";
import DataList from "../components/DataList";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import { font, palette, space } from "../layout/theme";
import { changePassword, getSessionUser, InvalidCredentialsError } from "../lib/auth";
import { humanizeError } from "../lib/humanizeError";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
    Form,
    FormControl,
    FormDescription,
    FormField,
    FormItem,
    FormLabel,
    FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

import AccountTokensTab from "./account/AccountTokensTab";

// Account is the home of *user-level, server-side* settings:
//
//   • Identity   — read-only username / role / id card
//   • Password   — change-password form (ends other sessions; can also
//                  revoke the caller's PATs)
//   • Tokens     — manage user-self PATs (`pat_*`)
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
            bodyPadding={8}
        >
            <div style={{ maxWidth: 720 }}>
                <Tabs defaultValue="identity">
                    <TabsList data-testid="account-tabs" className="mb-4">
                        <TabsTrigger value="identity">Identity</TabsTrigger>
                        <TabsTrigger value="password">Password</TabsTrigger>
                        <TabsTrigger value="tokens">Tokens</TabsTrigger>
                    </TabsList>

                    <TabsContent value="identity" className="space-y-4">
                        {user && (
                            <Card header="Identity" padding={5}>
                                <DataList
                                    items={[
                                        { label: "username", value: <Mono>{user.username}</Mono> },
                                        { label: "role", value: user.role },
                                        { label: "id", value: <Mono>{user.id}</Mono> },
                                    ]}
                                />
                            </Card>
                        )}
                    </TabsContent>

                    <TabsContent value="password" className="space-y-4">
                        <Card header="Change password" padding={5}>
                            <p
                                style={{
                                    color: palette.textSecondary,
                                    fontSize: font.size.sm,
                                    lineHeight: 1.5,
                                    marginTop: 0,
                                    marginBottom: space[4],
                                }}
                            >
                                Updating your password ends your sessions on other
                                devices. Personal access tokens keep working unless you
                                also revoke them below.
                            </p>
                            <Form {...pwForm}>
                                <form
                                    onSubmit={pwForm.handleSubmit(handlePasswordChange)}
                                    className="space-y-4"
                                >
                                    <FormField
                                        control={pwForm.control}
                                        name="old_password"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>Current password</FormLabel>
                                                <FormControl>
                                                    <Input type="password" autoFocus {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={pwForm.control}
                                        name="new_password"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>New password</FormLabel>
                                                <FormControl>
                                                    <Input type="password" {...field} />
                                                </FormControl>
                                                <FormDescription>Min 8 characters.</FormDescription>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={pwForm.control}
                                        name="confirm"
                                        render={({ field }) => (
                                            <FormItem>
                                                <FormLabel>Confirm new password</FormLabel>
                                                <FormControl>
                                                    <Input type="password" {...field} />
                                                </FormControl>
                                                <FormMessage />
                                            </FormItem>
                                        )}
                                    />
                                    <FormField
                                        control={pwForm.control}
                                        name="revoke_tokens"
                                        render={({ field }) => (
                                            <FormItem className="flex flex-row items-center gap-2">
                                                <FormControl>
                                                    <Checkbox
                                                        checked={field.value}
                                                        onCheckedChange={(v) =>
                                                            field.onChange(v === true)
                                                        }
                                                    />
                                                </FormControl>
                                                <FormLabel className="font-normal">
                                                    Also revoke my personal access tokens
                                                </FormLabel>
                                            </FormItem>
                                        )}
                                    />
                                    <div className="flex justify-end">
                                        <Button
                                            type="submit"
                                            disabled={pwForm.formState.isSubmitting}
                                        >
                                            {pwForm.formState.isSubmitting && (
                                                <Loader2 className="size-3.5 animate-spin" />
                                            )}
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
                </Tabs>
            </div>
        </PageShell>
    );
}
