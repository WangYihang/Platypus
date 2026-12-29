import { cn } from "@/lib/cn";
import { useState } from "react";

import Field from "@/components/Field";
import { Input } from "@/components/ui/input";
import { codeRefused, codeRefusedText } from "@/lib/codeRefused";
import { useT } from "@/i18n";

/** The code after the password, for a page that signs in: login without a
 *  code first, and with it once refused(error) was true. */
export function useSignInCode() {
    const [needed, setNeeded] = useState(false);
    const [code, setCode] = useState("");
    const [error, setError] = useState<string>();
    return {
        needed,
        code,
        error,
        /** What login() takes. */
        given: code.trim() || undefined,
        ready: !needed || code.trim() !== "",
        setCode,
        refused(this: void, err: unknown): boolean {
            if (!codeRefused(err) || err.body.passkey_hosts) return false; // no code helps then
            setNeeded(true);
            setCode("");
            setError(err.body.reason === "missing" ? undefined : codeRefusedText(err));
            return true;
        },
        /** Back to the password. */
        reset(this: void) {
            setNeeded(false);
            setCode("");
            setError(undefined);
        },
    };
}

export type SignInCode = ReturnType<typeof useSignInCode>;

/** What the step after the password asks, and the field for it. */
export function SignInCodeField({ step }: { step: SignInCode }) {
    const t = useT();
    return (
        <>
            <p className="text-sm text-text-secondary">{t("common:secondFactor.intro")}</p>
            <CodeField
                value={step.code}
                onChange={step.setCode}
                error={step.error}
                hint={t("common:secondFactor.noPhone")}
                wide
            />
        </>
    );
}

interface Props {
    label?: string;
    value: string;
    onChange: (code: string) => void;
    error?: string;
    hint?: string;
    /** Only six digits, no recovery code: a phone then shows its digits. */
    digits?: boolean;
    autoFocus?: boolean;
    /** As wide as the button below it. */
    wide?: boolean;
}

// CodeField takes the six digits of an authenticator app, or a recovery code.
export default function CodeField({ label, value, onChange, error, hint, digits = false, autoFocus = true, wide = false }: Props) {
    const t = useT();
    return (
        <Field label={label ?? t("common:secondFactor.code")} error={error} hint={hint}>
            <Input
                autoFocus={autoFocus}
                autoComplete="one-time-code"
                autoCapitalize="none"
                spellCheck={false}
                inputMode={digits ? "numeric" : undefined}
                className={cn("font-mono text-base tracking-widest", !wide && "max-w-72")}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                aria-invalid={!!error}
                data-testid="second-factor-code"
            />
        </Field>
    );
}
