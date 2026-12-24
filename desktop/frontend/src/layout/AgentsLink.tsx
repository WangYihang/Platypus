import { Bot } from "lucide-react";
import type { ComponentProps } from "react";
import { NavLink } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

// AgentsLink is a button of the top bar. On a phone that has no room for it,
// and it is an entry of the user menu. NavLink says when it is the open page.
export default function AgentsLink({ className, ...props }: Omit<ComponentProps<typeof Button>, "asChild" | "children">) {
    const t = useT();
    return (
        <Button asChild size="sm" className={className} {...props}>
            <NavLink to="/account/ai-agents">
                <Bot />
                {t("layout:user.agents")}
            </NavLink>
        </Button>
    );
}
