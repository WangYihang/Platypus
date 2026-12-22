import { Input } from "@/components/ui/input";
import { font, palette } from "../../../../layout/theme";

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
            <Input
                type="number"
                inputMode="numeric"
                placeholder="1"
                value={patMaxUses ?? ""}
                onChange={(e) =>
                    onChange(e.target.value === "" ? undefined : Number(e.target.value))
                }
            />
            <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                Default is 1 redemption.
            </div>
        </div>
    );
}
