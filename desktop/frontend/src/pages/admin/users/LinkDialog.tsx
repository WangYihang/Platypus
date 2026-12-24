import CopyBlock from "@/components/CopyBlock";
import SecretDialog from "@/components/SecretDialog";
import type { NewLink } from "@/lib/api";
import { defaultServerURL, getActiveServer } from "@/lib/servers";
import { clockTime } from "@/lib/time";
import { useT } from "@/i18n";

export interface MadeLink extends NewLink {
    kind: "invitation" | "password";
    /** Whom to send it to. */
    recipient: string;
}

// LinkDialog shows the address of a new link, once.
export default function LinkDialog({ link, onClose }: { link: MadeLink; onClose: () => void }) {
    const t = useT();
    // A browser keeps what follows the # to itself, so no log has it.
    const address = `${getActiveServer()?.url ?? defaultServerURL()}/link#${link.secret}`;
    return (
        <SecretDialog
            open
            title={t(`admin:links.made.${link.kind}`)}
            description={t("admin:links.made.description", { recipient: link.recipient, until: clockTime(link.expires_at) ?? "" })}
            onSaved={onClose}
        >
            <CopyBlock text={address} />
            <p className="text-sm text-text-secondary">{t(`admin:links.made.${link.kind}Note`)}</p>
            <p className="text-sm text-text-secondary">{t("admin:links.whoUsed")}</p>
        </SecretDialog>
    );
}
