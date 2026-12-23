import { Map as MapIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useT } from "@/i18n";
import type { Host } from "@/lib/api";

import { quickPathsForHost } from "./quickPaths";

/** The usual places of the host to go to. */
export default function QuickPathsMenu({ host, onCd }: { host: Host | null; onCd: (path: string) => void }) {
    const t = useT();
    const quickPaths = quickPathsForHost(host);
    if (!quickPaths) return null;
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("files:nav.common")}
                    title={t("files:nav.common")}
                    data-testid="files-goto"
                >
                    <MapIcon className="size-3.5" />
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-[180px]">
                <DropdownMenuLabel>{t("files:nav.goTo")}</DropdownMenuLabel>
                <DropdownMenuSeparator />
                {quickPaths.map((p) => (
                    <DropdownMenuItem key={p.path} onSelect={() => onCd(p.path)} title={p.title} className="font-mono text-xs">
                        {p.label}
                        <span className="ml-auto text-xs text-muted-foreground">{p.path}</span>
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
