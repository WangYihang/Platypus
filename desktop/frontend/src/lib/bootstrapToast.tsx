// Shared post-bootstrap "Admin created" toast. The server deletes
// <data-dir>/bootstrap.secret right after the first admin is created;
// the toast says so and reminds the operator of copies made elsewhere.
//
// We render it sticky (no auto-dismiss) with an explicit "Got it"
// dismiss action — the previous 8s auto-dismiss meant operators
// reading the wizard's last step would miss it entirely. Centralising
// the wording so Onboarding / Login / AddServerDialog can't drift.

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
