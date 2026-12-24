import { useT } from "@/i18n";
import type { AccountPAT } from "@/lib/api";

/** In which projects a token works, and from where. */
export default function TokenReach({ token }: { token: AccountPAT }) {
    const t = useT();
    return (
        <>
            {token.all_projects ? t("account:tokens.everyProject") : token.projects?.join(", ") || t("account:tokens.noProject")}
            {token.addresses && <span className="block text-xs">{t("account:tokens.from.only", { addresses: token.addresses.join(", ") })}</span>}
        </>
    );
}
