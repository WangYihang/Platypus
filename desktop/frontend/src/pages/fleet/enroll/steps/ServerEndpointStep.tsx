import { font, palette } from "../../../../layout/theme";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";

interface Props {
    serverEndpoint: string;
    onChange: (v: string) => void;
}

export default function ServerEndpointStep({ serverEndpoint, onChange }: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-server">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:server.hint")}
            </div>
            <Input
                autoFocus
                placeholder="203.0.113.5:13337"
                value={serverEndpoint}
                onChange={(e) => onChange(e.target.value)}
            />
            <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                {t("enrollment:server.default")}
            </div>
        </div>
    );
}
