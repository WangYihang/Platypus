import { NAME_MAX } from "@/lib/names";
import { Input } from "@/components/ui/input";
import { font, palette } from "../../../../layout/theme";
import { useT } from "@/i18n";

interface Props {
    description: string;
    onChange: (v: string) => void;
}

export default function DescriptionStep({ description, onChange }: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-description">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:note.hint")}
            </div>
            <Input
                autoFocus
                placeholder={t("enrollment:form.noteExample")}
                value={description}
                maxLength={NAME_MAX}
                onChange={(e) => onChange(e.target.value)}
            />
        </div>
    );
}
