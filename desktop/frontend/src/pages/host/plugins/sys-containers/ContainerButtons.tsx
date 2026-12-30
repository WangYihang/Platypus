import { MoreHorizontal, TerminalSquare } from "lucide-react";

import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useT } from "@/i18n";
import type { Container } from "@/lib/api";

import { HostActionButton, useLookOnly } from "../../HostContext";
import { type ContainerActions, actionsFor, nameOf } from "./useContainerActions";

interface Props {
    container: Container;
    actions: ContainerActions;
    showLogs: () => void;
    openTerminal: () => void;
}

// ContainerButtons are the buttons at the end of a container's row.
// Kubernetes would undo what is done to its containers, so they have none.
export default function ContainerButtons({ container: c, actions, showLogs, openTerminal }: Props) {
    const t = useT();
    const lookOnly = useLookOnly();
    if (c.runtime === "cri") return null;
    const name = nameOf(c);
    const possible = actionsFor(c);
    return (
        <div className="flex items-center gap-1 md:justify-end">
            <HostActionButton
                needs="files:read"
                size="sm"
                variant="outline"
                otherwise={lookOnly}
                aria-label={t("collected:containers.actions.logsOf", { name })}
                onClick={showLogs}
            >
                {t("collected:containers.actions.logs")}
            </HostActionButton>
            <HostActionButton
                needs="hosts:exec"
                size="icon-sm"
                variant="outline"
                otherwise={c.state === "running" ? "" : t("collected:containers.actions.notRunning")}
                aria-label={t("collected:containers.actions.terminalOf", { name })}
                title={t("collected:containers.actions.terminalOf", { name })}
                onClick={openTerminal}
            >
                <TerminalSquare />
            </HostActionButton>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <HostActionButton
                        needs="hosts:exec"
                        size="icon-sm"
                        variant="ghost"
                        disabled={possible.length === 0}
                        loading={!!actions.acting(c.id)}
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
