import { HelpCircle } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { RoleChoice } from "@/lib/api";
import { roleDescription } from "@/lib/roleDescription";
import { translated, useT } from "@/i18n";

// RoleHelpIcon explains the roles, in the words of the roles table, on
// hover and to screen readers. A button, so the keyboard reaches it.
export default function RoleHelpIcon({ roles = [] }: { roles?: readonly RoleChoice[] }) {
    const t = useT();
    const summary = roles.map((r) => `${translated("common:roles", r.slug, r.name)}: ${roleDescription(r) || t("common:role.noDescription")}`).join("\n");
    return (
        <Button
            variant="ghost"
            size="icon-xs"
            className="cursor-help align-middle text-text-muted"
            type="button"
            aria-label={t("common:role.help", { roles: summary })}
            title={summary}
        >
            <HelpCircle className="size-3" />
        </Button>
    );
}
