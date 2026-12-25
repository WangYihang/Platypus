import CopyBlock from "@/components/CopyBlock";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

import type { Certificate } from "./viewer";

/** Desktops may have another one than Windows made, so this asks which is used. */
const SHOW = `$used = (Get-CimInstance Win32_TSGeneralSetting -Namespace root/cimv2/terminalservices).SSLCertificateSHA1Hash
$raw = (Get-ChildItem Cert:\\LocalMachine -Recurse | Where-Object Thumbprint -eq $used)[0].RawData
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($raw)) -replace '-'`;

interface Props {
    certificate: Certificate;
    onAccept: () => void;
    onCancel: () => void;
}

// CertificateQuestion asks before the password goes to a desktop whose
// certificate nobody has accepted.
export default function CertificateQuestion({ certificate: { changed, sha256 }, onAccept, onCancel }: Props) {
    const t = useT();
    return (
        <section className="grid max-w-180 gap-4" aria-label={t("desktop:certificate.title")}>
            <Alert tone="warning">{t(changed ? "desktop:certificate.changed" : "desktop:certificate.new")}</Alert>
            <div className="grid gap-1 text-sm">
                <span className="font-medium">{t("desktop:certificate.fingerprint")}</span>
                {/* Written as Windows writes it. */}
                <code className="break-all">{sha256.toUpperCase()}</code>
                <span className="mt-2 text-text-secondary">{t("desktop:certificate.compare")}</span>
                <CopyBlock text={SHOW} />
            </div>
            <div className="flex gap-2">
                <Button size="sm" variant={changed ? "destructive" : "default"} onClick={onAccept}>
                    {t("desktop:certificate.accept")}
                </Button>
                <Button size="sm" variant="outline" autoFocus onClick={onCancel}>
                    {t("common:actions.cancel")}
                </Button>
            </div>
        </section>
    );
}
