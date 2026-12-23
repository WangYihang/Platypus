import { RotateCw } from "lucide-react";
import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/cn";
import { refreshPage, usePageLoad } from "@/lib/refreshPage";
import { locale, useT } from "@/i18n";

// RefreshButton loads the open page again. The top bar has it, so no page
// needs its own; a button that makes a host or the server do something
// first says what in its name.
export default function RefreshButton() {
    const t = useT();
    const client = useQueryClient();
    const { loading } = usePageLoad();
    const [said, setSaid] = useState("");

    async function refresh() {
        setSaid(t("common:refresh.running"));
        await refreshPage(client);
        setSaid(t("common:refresh.done"));
    }

    return (
        <>
            <Tooltip>
                <TooltipTrigger asChild>
                    {/* Never disabled: it would lose the keyboard focus each
                        time the page loads something by itself. */}
                    <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="size-8 p-0! max-md:size-9"
                        aria-label={t("common:refresh.do")}
                        aria-busy={loading || undefined}
                        data-testid="top-bar-refresh"
                        onClick={() => void refresh()}
                    >
                        {/* The delay keeps it still for what takes no time. */}
                        <RotateCw
                            data-slot={loading ? "spinner" : undefined}
                            className={cn("size-3.5!", loading && "animate-spin [animation-delay:150ms]")}
                        />
                    </Button>
                </TooltipTrigger>
                <TooltipContent collisionPadding={8}>
                    <PageAge />
                </TooltipContent>
            </Tooltip>
            <span role="status" className="sr-only">
                {said}
            </span>
        </>
    );
}

// PageAge names the oldest of what the page shows, as its parts load on
// their own.
function PageAge() {
    const t = useT();
    const { since } = usePageLoad();
    if (!since) return t("common:refresh.page");
    return t("common:refresh.pageSince", { time: new Date(since).toLocaleTimeString(locale()) });
}
