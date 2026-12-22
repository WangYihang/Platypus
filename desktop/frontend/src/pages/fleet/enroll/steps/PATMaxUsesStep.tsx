import { font, palette } from "../../../../layout/theme";
import NumberInput from "@/components/NumberInput";
import Field from "@/components/Field";

interface Props {
    patMaxUses: number | undefined;
    onChange: (v: number | undefined) => void;
}

export default function PATMaxUsesStep({ patMaxUses, onChange }: Props) {
    return (
        <div className="space-y-3" data-testid="enroll-wizard-pat-max-uses">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                Set max redemptions for each PAT minted from this install link.
                (Use the previous step for how many times the URL itself can be fetched.)
            </div>
            <Field label="Token max uses" hint="Default is 1 redemption.">
                <NumberInput placeholder="1" value={patMaxUses} onChange={onChange} />
            </Field>
        </div>
    );
}
