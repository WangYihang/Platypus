import { font, palette } from "../../../../layout/theme";
import { formatSeconds } from "../../../../lib/time";
import NumberInput from "@/components/NumberInput";
import Field from "@/components/Field";
import { useT } from "@/i18n";

interface Props {
    ttlSeconds: number | undefined;
    onChange: (v: number | undefined) => void;
    maxUses: number | undefined;
    onMaxUsesChange: (v: number | undefined) => void;
}

export default function TTLStep({
    ttlSeconds,
    onChange,
    maxUses,
    onMaxUsesChange,
}: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-ttl">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:uses.hint")}
            </div>
            <Field
                label={t("enrollment:form.ttl")}
                hint={
                    typeof ttlSeconds === "number" && ttlSeconds > 0
                        ? t("enrollment:uses.current", { time: formatSeconds(ttlSeconds) })
                        : t("enrollment:uses.ttlDefault")
                }
            >
                <NumberInput placeholder={t("enrollment:form.installTtlExample")} value={ttlSeconds} onChange={onChange} />
            </Field>
            <Field
                label={t("enrollment:uses.url")}
                hint={t("enrollment:uses.urlHint")}
            >
                <NumberInput
                    placeholder="1"
                    data-testid="enroll-wizard-install-max-uses"
                    value={maxUses}
                    onChange={onMaxUsesChange}
                />
            </Field>
        </div>
    );
}
