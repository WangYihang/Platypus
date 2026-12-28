import { type FormEvent, useState } from "react";

import Field from "@/components/Field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";

interface Props {
    needs: string[];
    rdp: boolean;
    /** It was open, and the connection broke. */
    again: boolean;
    /** The name that was typed before. */
    name: string;
    onSubmit: (credentials: { username: string; password: string }) => void;
    onCancel: () => void;
}

// SignIn asks for what the desktop wants to know. Of that, only the name is kept.
export default function SignIn({ needs, rdp, again, name, onSubmit, onCancel }: Props) {
    const t = useT();
    const [username, setUsername] = useState(name);
    const [password, setPassword] = useState("");
    function submit(e: FormEvent) {
        e.preventDefault();
        onSubmit({ username, password });
    }
    const asksName = needs.includes("username");
    return (
        <form className="grid max-w-100 gap-4" aria-label={t("desktop:signIn.title")} onSubmit={submit}>
            <div className="grid gap-1 text-sm">
                <span className="font-medium">{t(again ? "desktop:signIn.again" : "desktop:signIn.title")}</span>
                <span className="text-text-secondary">{t(again ? "desktop:signIn.textAgain" : rdp ? "desktop:signIn.textRdp" : "desktop:signIn.text")}</span>
            </div>
            {asksName && (
                <Field label={t("desktop:signIn.username")} hint={rdp ? t("desktop:signIn.domain") : undefined}>
                    <Input autoFocus={!name} autoComplete="off" spellCheck={false} value={username} onChange={(e) => setUsername(e.target.value)} />
                </Field>
            )}
            <Field label={t("desktop:signIn.password")}>
                <Input autoFocus={!asksName || !!name} type="password" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <div className="flex gap-2">
                <Button type="submit" size="sm" disabled={asksName && !username.trim()}>
                    {t("desktop:signIn.submit")}
                </Button>
                <Button type="button" size="sm" variant="outline" onClick={onCancel}>
                    {t("common:actions.cancel")}
                </Button>
            </div>
        </form>
    );
}
