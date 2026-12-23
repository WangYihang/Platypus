import { font, palette } from "../../../../layout/theme";
import NumberInput from "@/components/NumberInput";
import Field from "@/components/Field";
import { useT } from "@/i18n";

interface Props {
    patMaxUses: number | undefined;
    onChange: (v: number | undefined) => void;
}

export default function PATMaxUsesStep({ patMaxUses, onChange }: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-pat-max-uses">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:uses.tokenHint")}
            </div>
            <Field label={t("enrollment:uses.token")} hint={t("enrollment:uses.tokenDefault")}>
                <NumberInput placeholder="1" value={patMaxUses} onChange={onChange} />
            </Field>
        </div>
    );
}
