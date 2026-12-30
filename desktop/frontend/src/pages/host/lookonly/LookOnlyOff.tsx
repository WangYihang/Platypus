import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";
import { type LookOnlyHost, lookOnlyOff, ownAgentUser } from "@/lib/lookOnly";

/** How the option ends: only on the host itself. */
export default function LookOnlyOff({ host }: { host: LookOnlyHost }) {
    const t = useT();
    const user = ownAgentUser(host);
    return (
        <div className="grid gap-2 text-sm text-text-secondary">
            <p>{host.os === "windows" ? t("lookOnly:off.windows") : user ? t("lookOnly:off.asUser", { user }) : t("lookOnly:off.how")}</p>
            <div className="text-left">
                <CopyBlock text={lookOnlyOff(host)} />
            </div>
            <p>{t("lookOnly:off.path")}</p>
        </div>
    );
}
