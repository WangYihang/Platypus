import { HelpCircle } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { RoleChoice } from "@/lib/api";

// RoleHelpIcon explains the roles, in the words of the roles table, on
// hover and to screen readers. A button, so the keyboard reaches it.
export default function RoleHelpIcon({ roles = [] }: { roles?: readonly RoleChoice[] }) {
    const summary = roles.map((r) => `${r.name}: ${r.description || "no description"}`).join("\n");
    return (
        <Button
            variant="ghost"
            size="icon-xs"
            className="cursor-help align-middle text-text-muted"
            type="button"
            aria-label={`Role descriptions: ${summary}`}
            title={summary}
        >
            <HelpCircle className="size-3" />
        </Button>
    );
}
