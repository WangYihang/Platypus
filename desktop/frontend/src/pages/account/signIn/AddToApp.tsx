import CopyButton from "@/components/CopyButton";
import { Button } from "@/components/ui/button";
import type { NewSecondFactor } from "@/lib/api";
import { useT } from "@/i18n";

import QRCode from "./QRCode";

const inFours = (secret: string) => secret.match(/.{1,4}/g)?.join(" ") ?? "";

// AddToApp gives a new secret to an authenticator app. A phone cannot scan
// its own screen, so there a link that opens the app comes first.
export default function AddToApp({ made }: { made: NewSecondFactor }) {
    const t = useT();
    return (
        <div className="flex flex-col-reverse gap-4 sm:flex-row sm:items-center">
            <div className="grid gap-2">
                <p className="text-sm text-text-secondary sm:hidden">{t("account:secondFactor.app.otherPhone")}</p>
                <QRCode text={made.uri} label={t("account:secondFactor.app.qrCode")} />
            </div>
            <div className="grid min-w-0 justify-items-start gap-2 text-sm">
                <Button asChild className="sm:hidden">
                    <a href={made.uri}>{t("account:secondFactor.app.open")}</a>
                </Button>
                <p className="hidden sm:block">{t("account:secondFactor.app.scan")}</p>
                <p className="text-text-secondary">{t("account:secondFactor.app.typeKey")}</p>
                <code className="font-mono text-sm break-words" data-testid="second-factor-key">
                    {inFours(made.secret)}
                </code>
                <CopyButton text={made.secret} label={t("account:secondFactor.app.copyKey")} />
            </div>
        </div>
    );
}
