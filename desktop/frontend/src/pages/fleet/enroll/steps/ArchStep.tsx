import Mono from "../../../../components/Mono";
import { font, palette, space } from "../../../../layout/theme";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import { archLabel, osLabel } from "../../../enrollment/platforms";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

interface Props {
    os: string;
    archList: string[];
    value: string;
    onChange: (next: string) => void;
}

// ArchStep is step 2 of the EnrollAgentWizard. When OS was skipped,
// there's nothing to filter the arch list by — so we render an
// explanatory note instead of an empty toggle row, which would read
// as "broken UI". The operator can either go back and pick an OS or
// move on (both fields stay empty, install script auto-detects).
export default function ArchStep({ os, archList, value, onChange }: Props) {
    const t = useT();
    if (!os) {
        return (
            <div
                style={{
                    fontSize: font.size.sm,
                    color: palette.textSecondary,
                    padding: `${space[3]} 0`,
                }}
            >
                {t("enrollment:platform.noOs")}
            </div>
        );
    }
    return (
        <div className="space-y-3">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                <Trans k="enrollment:platform.chooseArch" values={{ os: osLabel(os) }} parts={{ os: <Mono /> }} />
            </div>
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                value={value}
                onValueChange={onChange}
                className="flex-wrap justify-start"
                data-testid="enroll-wizard-arch"
            >
                {archList.map((a) => (
                    <ToggleGroupItem key={a} value={a}>
                        {archLabel(a)}
                    </ToggleGroupItem>
                ))}
            </ToggleGroup>
        </div>
    );
}
