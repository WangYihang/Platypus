import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { getSecondFactor, secondFactorCoverage } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// WhoIsWithout says, before the choice is saved, how many people requiring a
// second factor sends to the setup page, and that the user needs one first.
export default function WhoIsWithout({ chosen }: { chosen: string }) {
    const t = useT();
    const asks = chosen === "administrators" || chosen === "everybody";
    const own = useQuery({ queryKey: qk.secondFactor(), queryFn: getSecondFactor, enabled: asks });
    const counts = useQuery({ queryKey: qk.secondFactorCoverage(), queryFn: secondFactorCoverage, enabled: asks });
    if (!asks) return null;
    if (own.data && !own.data.enabled) {
        return (
            <Alert tone="warning" className="mt-2">
                <Trans k="admin:settings.secondFactor.yoursFirst" parts={{ account: <Link className="underline" to="/account/sign-in" /> }} />
            </Alert>
        );
    }
    if (counts.error) return <InlineError className="mt-2" error={counts.error} onRetry={() => counts.refetch()} />;
    if (!counts.data) return null;
    const { users, without } = counts.data[chosen];
    return (
        <Alert tone={without > 0 ? "warning" : "info"} className="mt-2">
            {without > 0
                ? t("admin:settings.secondFactor.without", { count: without, users })
                : t("admin:settings.secondFactor.allHave")}
        </Alert>
    );
}
