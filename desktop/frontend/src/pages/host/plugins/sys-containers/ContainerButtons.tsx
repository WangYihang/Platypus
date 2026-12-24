import { MoreHorizontal } from "lucide-react";

import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useT } from "@/i18n";
import type { Container } from "@/lib/api";

import { HostActionButton } from "../../HostContext";
import { type ContainerActions, actionsFor, nameOf } from "./useContainerActions";

// ContainerButtons are the buttons at the end of a container's row.
// Kubernetes would undo what is done to its containers, so they have none.
export default function ContainerButtons({ container: c, actions, showLogs }: { container: Container; actions: ContainerActions; showLogs: () => void }) {
    const t = useT();
    if (c.runtime === "cri") return null;
    const name = nameOf(c);
    const possible = actionsFor(c);
    return (
        <div className="flex items-center gap-1 md:justify-end">
            <HostActionButton needs="files:read" size="sm" variant="outline" aria-label={t("collected:containers.actions.logsOf", { name })} onClick={showLogs}>
                {t("collected:containers.actions.logs")}
            </HostActionButton>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <HostActionButton
                        needs="hosts:exec"
                        size="icon-sm"
                        variant="ghost"
                        disabled={possible.length === 0}
                        loading={actions.starting === c.id}
                        aria-label={t("collected:containers.actions.more", { name })}
                    >
                        <MoreHorizontal />
                    </HostActionButton>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                    {possible.map((action) => (
                        <DropdownMenuItem key={action} variant={action === "stop" ? "destructive" : "default"} onSelect={() => actions.run(c, action)}>
                            {t(`collected:containers.actions.${action}`)}
                        </DropdownMenuItem>
                    ))}
                </DropdownMenuContent>
            </DropdownMenu>
        </div>
    );
}
