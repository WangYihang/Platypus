import Field from "@/components/Field";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";

// AccountPasswordField asks for the caller's own password again, before
// something that a stolen session must not do.
export default function AccountPasswordField({ value, onChange, autoFocus }: { value: string; onChange: (value: string) => void; autoFocus?: boolean }) {
    const t = useT();
    return (
        <Field label={t("common:accountPassword.label")} hint={t("common:accountPassword.hint")}>
            <Input
                type="password"
                autoComplete="current-password"
                autoFocus={autoFocus}
                value={value}
                onChange={(e) => onChange(e.target.value)}
            />
        </Field>
    );
}
