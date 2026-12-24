import { RadioGroup } from "radix-ui";

import Field from "@/components/Field";
import NumberInput from "@/components/NumberInput";
import RadioLine from "@/components/RadioLine";
import { useT } from "@/i18n";
import { asDay, dayIn } from "@/pages/access/Summary";

interface Props {
    /** The end of the token now. */
    end: string;
    /** Days from now; null keeps the end, 0 is an empty field. */
    days: number | null;
    onChange: (days: number | null) => void;
}

/** How long a new token works, if nobody chooses. */
export const USUAL_DAYS = 90;

// EndChoice keeps the end of a token, or gives it another.
export default function EndChoice({ end, days, onChange }: Props) {
    const t = useT();
    return (
        <div className="grid gap-2">
            <RadioGroup.Root
                aria-label={t("account:tokens.secret.tokenEnds")}
                value={days === null ? "keep" : "change"}
                onValueChange={(v) => onChange(v === "keep" ? null : USUAL_DAYS)}
                className="grid gap-2"
            >
                <p className="text-sm font-medium">{t("account:tokens.secret.tokenEnds")}</p>
                <RadioLine value="keep">{t("account:tokens.secret.keepEnd", { date: asDay(new Date(end)) })}</RadioLine>
                <RadioLine value="change">{t("account:tokens.secret.changeEnd")}</RadioLine>
            </RadioGroup.Root>
            {days !== null && (
                <Field label={t("account:tokens.new.days")} hint={days > 0 && t("access:summary.ends", { date: dayIn(days) })}>
                    <NumberInput
                        min={1}
                        max={365}
                        value={days || undefined}
                        onChange={(n) => onChange(Math.min(365, Math.max(0, Math.trunc(n ?? 0))))}
                    />
                </Field>
            )}
        </div>
    );
}
