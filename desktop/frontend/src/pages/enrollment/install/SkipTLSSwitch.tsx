import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import type { IssueInstallResponse } from "@/lib/api";

interface Props {
    result: IssueInstallResponse;
    checked: boolean;
    onChange: (skip: boolean) => void;
}

// What the server found about its certificate, always shown, and — folded
// away — the switch that skips the check. The command checks the server by
// default; the switch is for a certificate that is expired or for another
// name, or a proxy whose CA the server cannot get. It starts off.
export default function SkipTLSSwitch({ result, checked, onChange }: Props) {
    const t = useT();
    // When the server could not check the address but carries its own CA, say
    // so and warn about a public-certificate proxy in front, rather than lead
    // with the skip switch.
    const unknown = result.carries_server_ca ? "unknownCarries" : result.skip_tls_verify ? "unknownSkip" : "unknown";
    return (
        <>
            <p className="basis-full text-xs text-text-muted" data-testid="server-certificate">
                {t(`enrollment:certificate.${result.certificate === "unknown" ? unknown : result.certificate}`)}
            </p>
            <details className="basis-full">
                <summary className="cursor-pointer text-xs text-text-muted" data-testid="skip-tls-details">
                    {t("enrollment:issued.trustDetails")}
                </summary>
                <p className="mt-2 text-xs text-text-muted" data-testid="skip-tls-why">
                    {t("enrollment:issued.skipTlsWhy")}
                </p>
                <label className="mt-2 flex cursor-pointer items-center gap-2 text-xs text-text-muted">
                    <Switch checked={checked} onCheckedChange={onChange} data-testid="skip-tls-toggle" />
                    {t("enrollment:issued.skipTls")}
                </label>
            </details>
        </>
    );
}
