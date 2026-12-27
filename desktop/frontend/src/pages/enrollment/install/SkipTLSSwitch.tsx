import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import type { IssueInstallResponse } from "@/lib/api";

interface Props {
    result: IssueInstallResponse;
    checked: boolean;
    onChange: (skip: boolean) => void;
}

// Whether the install command skips the check of the server's certificate, with what the
// server found about that certificate. The server's advice is the start value.
export default function SkipTLSSwitch({ result, checked, onChange }: Props) {
    const t = useT();
    const unknown = result.skip_tls_verify ? "unknownSkip" : "unknown";
    return (
        <>
            <label className="flex cursor-pointer items-center gap-2 text-xs text-text-muted" title={t("enrollment:issued.skipTlsWhy")}>
                <Switch checked={checked} onCheckedChange={onChange} data-testid="skip-tls-toggle" />
                {t("enrollment:issued.skipTls")}
            </label>
            <p className="basis-full text-xs text-text-muted" data-testid="server-certificate">
                {t(`enrollment:certificate.${result.certificate === "unknown" ? unknown : result.certificate}`)}
            </p>
        </>
    );
}
