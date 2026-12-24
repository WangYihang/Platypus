import { useEffect } from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { onActiveChange, onSessionChange, takeSignInNotice } from "@/lib/auth";
import { t } from "@/i18n";

// SignInNotice tells after signing in what the user should act on: somebody
// may know the password, or the recovery codes run out. It stays until it is
// dismissed.
export default function SignInNotice() {
    const navigate = useNavigate();
    useEffect(() => {
        const tell = () => {
            const notice = takeSignInNotice();
            if (!notice) return;
            const action = { label: t("common:secondFactor.notice.open"), onClick: () => void navigate("/account/sign-in") };
            if (notice.recoveryCodesLeft !== undefined) {
                toast.warning(t("common:secondFactor.notice.codesLeft", { count: notice.recoveryCodesLeft }), {
                    description: t("common:secondFactor.notice.newPhone"),
                    duration: Infinity,
                    action,
                });
            }
            // Last, so that it is in front.
            if (notice.wrongCodes > 0) {
                toast.warning(t("common:secondFactor.notice.wrongCodes", { count: notice.wrongCodes }), {
                    description: t("common:secondFactor.notice.changePassword"),
                    duration: Infinity,
                    action,
                });
            }
        };
        tell();
        const stops = [onSessionChange(tell), onActiveChange(tell)];
        return () => stops.forEach((stop) => stop());
    }, [navigate]);
    return null;
}
