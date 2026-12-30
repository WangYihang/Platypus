import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import Card from "@/components/Card";
import CheckboxLabel from "@/components/CheckboxLabel";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { type AccountPAT, listAccountPATs } from "@/lib/api";
import { InvalidCredentialsError, changePassword } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { longEnough, passwordRefused, tooShort, useShortestPassword } from "@/lib/newPassword";
import { z } from "@/lib/zod";
import { t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const passwordSchema = (shortest: number) => z
    .object({
        old_password: z.string().min(1, { error: () => t("account:password.currentRequired") }),
        new_password: z.string().refine((v) => longEnough(v, shortest), { error: () => tooShort(shortest) }),
        confirm: z.string().min(1, { error: () => t("account:password.required") }),
        keep_tokens: z.boolean(),
    })
    .refine((v) => v.confirm === v.new_password, {
        path: ["confirm"],
        error: () => t("account:password.mismatch"),
    });
type PasswordFormValues = z.infer<ReturnType<typeof passwordSchema>>;

// Revoked says what a new password ends besides the sessions. Without the tokens
// (undefined) they are not known yet, or not at all.
function Revoked({ tokens }: { tokens: AccountPAT[] | undefined }) {
    const t = useT();
    if (!tokens) return <p className="text-sm">{t("account:password.revokesAll")}</p>;
    if (tokens.length === 0) return <p className="text-sm">{t("account:password.revokesLinks")}</p>;
    return (
        <div className="space-y-2 text-sm">
            <p>{t("account:password.revokes", { count: tokens.length })}</p>
            <ul className="max-h-60 divide-y divide-border overflow-y-auto rounded-md border border-border">
                {tokens.map((p) => (
                    <li key={p.token_id} className="flex items-center justify-between gap-4 px-3 py-2">
                        <span className="min-w-0 truncate" title={p.name}>{p.name}</span>
                        <span className="shrink-0 text-xs text-text-secondary">
                            {p.last_used_at ? <Trans k="account:password.lastUsed" parts={{ time: <RelativeTime value={p.last_used_at} /> }} /> : t("account:password.neverUsed")}
                        </span>
                    </li>
                ))}
            </ul>
        </div>
    );
}

// PasswordCard changes the user's own password.
export default function PasswordCard() {
    const t = useT();
    const navigate = useNavigate();
    const shortest = useShortestPassword();
    const pwForm = useForm<PasswordFormValues>({
        resolver: zodResolver(passwordSchema(shortest)),
        defaultValues: {
            old_password: "",
            new_password: "",
            confirm: "",
            keep_tokens: false,
        },
    });
    const keep = useWatch({ control: pwForm.control, name: "keep_tokens" });
    const { data: tokens } = useQuery({
        queryKey: ["accountPATs", "active"],
        queryFn: () => listAccountPATs(),
        select: (all) => all.filter((p) => Date.parse(p.expires_at) > Date.now()),
    });

    async function handlePasswordChange(v: PasswordFormValues) {
        try {
            await changePassword(v.old_password, v.new_password, !v.keep_tokens);
            toast.success(t("account:password.updated"));
            void navigate("/login", { replace: true });
        } catch (e) {
            if (e instanceof InvalidCredentialsError) {
                pwForm.setError("old_password", { message: t("common:errors.wrongCurrentPassword") });
                return;
            }
            const refused = passwordRefused(e);
            if (refused) {
                pwForm.setError("new_password", { message: refused });
                return;
            }
            toast.error(t("account:password.error", { error: humanizeError(e) }));
        }
    }

    return (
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
                        {(field) => <Input type="password" {...field} />}
                    </FormRow>
                    <FormRow
                        control={pwForm.control}
                        name="new_password"
                        label={t("account:password.new")}
                        description={t("common:password.hint", { count: shortest })}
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
                    <Revoked tokens={tokens} />
                    <CheckboxLabel
                        checked={keep}
                        onChange={(v) => pwForm.setValue("keep_tokens", v)}
                    >
                        {t(tokens?.length === 0 ? "account:password.keepLinks" : "account:password.keep")}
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
    );
}
