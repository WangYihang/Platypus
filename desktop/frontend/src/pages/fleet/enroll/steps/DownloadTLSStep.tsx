import { Switch } from "@/components/ui/switch";
import { font, palette } from "../../../../layout/theme";
import { useT } from "@/i18n";

interface Props {
    skipTLS: boolean;
    onSkipTLSChange: (v: boolean) => void;
}

export default function DownloadTLSStep({ skipTLS, onSkipTLSChange }: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-download-tls">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:tls.choose")}
            </div>
            <label
                className="flex items-center gap-2"
                style={{ fontSize: font.size.sm, color: palette.textSecondary, cursor: "pointer" }}
                title={t("enrollment:tls.effect")}
            >
                <Switch checked={skipTLS} onCheckedChange={onSkipTLSChange} />
                {t("enrollment:issued.skipTls")}
            </label>
            <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                {t("enrollment:tls.hint")}
            </div>
        </div>
    );
}
