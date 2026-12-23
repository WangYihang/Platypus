
import { font, palette } from "../../../../layout/theme";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import { osLabel } from "../../../enrollment/platforms";
import { PlatformsState } from "../steps";
import { useT } from "@/i18n";

interface Props {
    platforms: PlatformsState;
    osList: string[];
    value: string;
    onChange: (next: string) => void;
}

// OSStep is the manual OS picker. ToggleGroup is `single` so leaving
// it deselected — by clicking the active item again or by never
// picking — yields an empty `value`, which the caller maps to
// "auto-detect at runtime" on the wire. We don't enforce a pick.
//
// One-click presets (Linux x86_64, Windows x64, macOS Apple Silicon)
// used to live here as a "Quick start" row sourced from a static
// table; they now live in the wizard's first step (PickPresetStep)
// as persisted, project-scoped presets the operator owns. This step
// stays focused on the manual override.
export default function OSStep({
    platforms,
    osList,
    value,
    onChange,
}: Props) {
    const t = useT();
    return (
        <div className="space-y-3">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:platform.chooseOs")}
            </div>
            <ToggleGroup
                type="single"
                variant="outline"
                size="sm"
                value={value}
                onValueChange={onChange}
                disabled={platforms.status !== "ready"}
                className="flex-wrap justify-start"
                data-testid="enroll-wizard-os"
            >
                {osList.map((os) => (
                    <ToggleGroupItem key={os} value={os}>
                        {osLabel(os)}
                    </ToggleGroupItem>
                ))}
            </ToggleGroup>
            <PlatformsHint platforms={platforms} />
        </div>
    );
}

// PlatformsHint surfaces the four loading / ready / empty / error
// states the manifest fetch can land in. Lives next to OSStep
// because that's the only step that reads platform state directly.
function PlatformsHint({ platforms }: { platforms: PlatformsState }) {
    const t = useT();
    let body: string;
    if (platforms.status === "loading") {
        body = t("enrollment:platform.loading");
    } else if (platforms.status === "empty") {
        body = t("enrollment:platform.empty", { channel: platforms.channel });
    } else if (platforms.status === "error") {
        body = t("enrollment:platform.failed", { error: platforms.message });
    } else {
        body = t("enrollment:platform.pickOs");
        if (platforms.limited) {
            body += t("common:space") + t("enrollment:platform.limited", { why: platforms.limited });
        }
    }
    return <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>{body}</div>;
}
