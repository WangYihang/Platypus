import { useId, useState } from "react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "@/lib/zod";

import CheckboxLabel from "@/components/CheckboxLabel";
import Choices from "@/components/Choices";
import FormDialog from "@/components/FormDialog";
import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { type UserRow, newPasswordLink, updateUser } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { longEnough, passwordRefused, tooShort, useShortestPassword } from "@/lib/newPassword";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

import type { MadeLink } from "./LinkDialog";

const schema = (shortest: number) => z.object({
    password: z.string().refine((v) => longEnough(v, shortest), { error: () => tooShort(shortest) }),
});
type Values = z.infer<ReturnType<typeof schema>>;

interface Props {
    user: UserRow;
    onClose: () => void;
    onLink: (link: MadeLink) => void;
}

// ResetPasswordDialog makes a link with which the user sets a new password,
// or sets one for them. Mount it to open it.
export default function ResetPasswordDialog({ user, onClose, onLink }: Props) {
    const t = useT();
    const queryClient = useQueryClient();
    // Nobody makes a link for themselves.
    const self = user.id === getSessionUser()?.id;
    const [how, setHow] = useState<"link" | "password">(self ? "password" : "link");
    const [passkeys, setPasskeys] = useState(false);
    const passkeysWhen = useId();
    const shortest = useShortestPassword();
    const form = useForm<Values>({ resolver: zodResolver(schema(shortest)), defaultValues: { password: "" } });

    async function makeLink() {
        const link = await newPasswordLink(user.id, passkeys);
        void queryClient.invalidateQueries({ queryKey: qk.accountLinks() });
        onLink({ ...link, kind: "password", recipient: user.username });
        onClose();
    }

    async function setPassword(v: Values) {
        try {
            await updateUser(user.id, { password: v.password, ...(passkeys && { remove_passkeys: true }) });
        } catch (e) {
            const refused = passwordRefused(e);
            if (!refused) throw e;
            form.setError("password", { message: refused });
            return;
        }
        void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
        void queryClient.invalidateQueries({ queryKey: qk.accountLinks() });
        toast.success(t("admin:users.reset.done"));
        onClose();
    }

    const byLink = how === "link";
    return (
        <Form {...form}>
            <FormDialog
                open
                onOpenChange={onClose}
                title={t("admin:users.reset.of", { user: user.username })}
                description={t(byLink ? "admin:users.reset.linkDescription" : "admin:users.reset.description")}
                submitLabel={t(byLink ? "admin:links.create" : "admin:users.reset.do")}
                onSubmit={() => (byLink ? makeLink() : form.handleSubmit(setPassword)())}
                stays
            >
                {!self && (
                    <Choices
                        label={t("admin:users.reset.how")}
                        value={how}
                        onChange={setHow}
                        options={[
                            { value: "link", label: t("admin:users.reset.byLink") },
                            { value: "password", label: t("admin:links.typePassword") },
                        ]}
                    />
                )}
                {byLink ? (
                    user.second_factor && <p className="text-sm text-text-secondary">{t("admin:users.reset.factorStays")}</p>
                ) : (
                    <FormRow control={form.control} name="password" label={t("admin:users.reset.password")} description={t("common:password.hint", { count: shortest })}>
                        {(field) => <Input type="password" autoFocus {...field} />}
                    </FormRow>
                )}
                {!self && user.passkeys > 0 && (
                    <div className="grid gap-1">
                        <CheckboxLabel checked={passkeys} onChange={setPasskeys} aria-describedby={passkeysWhen}>
                            {t("admin:users.passkeys.too", { count: user.passkeys })}
                        </CheckboxLabel>
                        <p id={passkeysWhen} className="pl-6 text-sm text-text-secondary">
                            {t(byLink ? "admin:users.passkeys.tooWhenLink" : "admin:users.passkeys.tooWhen")}
                        </p>
                    </div>
                )}
            </FormDialog>
        </Form>
    );
}
