import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import CheckboxLabel from "@/components/CheckboxLabel";
import { Button } from "@/components/ui/button";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { InvalidCredentialsError, changePassword } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { z } from "@/lib/zod";
import { t, useT } from "@/i18n";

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

// PasswordCard changes the user's own password.
export default function PasswordCard() {
    const t = useT();
    const navigate = useNavigate();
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
    );
}
