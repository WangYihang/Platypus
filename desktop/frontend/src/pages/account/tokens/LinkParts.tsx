import CopyButton from "@/components/CopyButton";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { getSession } from "@/lib/auth";
import type { AccessDocument } from "@/pages/access/document";

import { tokenLink } from "./tokenLink";

// LinkNotice is there because anybody can make such a link.
export function LinkNotice({ filled }: { filled: boolean }) {
    const t = useT();
    if (!filled) return <Alert tone="danger">{t("account:tokens.link.unreadable")}</Alert>;
    return (
        <Alert tone="warning" title={t("account:tokens.link.filled")}>
            {t("account:tokens.link.filledNote")}
        </Alert>
    );
}

// ShareLink copies a link that fills in the form as it is now.
export function ShareLink({ doc }: { doc: AccessDocument }) {
    const t = useT();
    return (
        <div className="grid justify-items-start gap-1">
            <CopyButton text={tokenLink(getSession()?.serverURL ?? window.location.origin, doc)} label={t("account:tokens.link.copy")} />
            <p className="text-xs text-text-secondary">{t("account:tokens.link.copyNote")}</p>
        </div>
    );
}
