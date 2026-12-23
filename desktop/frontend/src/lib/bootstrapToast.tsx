// The toast after the first admin was created: the server has deleted bootstrap.secret,
// copies elsewhere remain. It stays until it is dismissed, as people read the last step
// first.

import { toast } from "sonner";

import Mono from "../components/Mono";
import Trans from "@/i18n/Trans";
import { t } from "../i18n";

export function showAdminCreatedToast(): void {
    toast.success(t("onboarding:adminCreated.title"), {
        description: (
            <Trans
                k="onboarding:adminCreated.description"
                parts={{ mono: <Mono /> }}
            />
        ),
        duration: Infinity,
        action: {
            label: t("common:actions.gotIt"),
            onClick: () => {
                /* sonner closes the toast on action click */
            },
        },
    });
}
