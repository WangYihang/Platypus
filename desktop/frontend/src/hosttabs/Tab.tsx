import { X } from "lucide-react";
import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { Link } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from "@/components/ui/context-menu";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

import { type HostTab, useHostTabs } from "./tabs";
import type { TabSigns } from "./useTabSigns";
import type { useTabActions } from "./useOpenHosts";

interface Props {
    tab: HostTab;
    at: number;
    /** Its name, if there are tabs of several. */
    project?: string;
    signs: TabSigns;
    /** The address is that of this host. */
    front: boolean;
    /** Its page is on the screen. */
    shown: boolean;
    actions: ReturnType<typeof useTabActions>;
    /** There is room for two hosts. */
    wide: boolean;
}

/** One tab. It is a link, so it can be opened in a window of its own too. */
export default function Tab({ tab, at, project, signs, front, shown, actions, wide }: Props) {
    const t = useT();
    const { tabs, closed, move } = useHostTabs();
    const { listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: tab.id });
    const others = tabs.filter((o) => o.id !== tab.id).map((o) => o.id);
    const last = closed[0];
    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <div
                    ref={setNodeRef}
                    {...listeners}
                    data-testid="host-tab"
                    data-front={front}
                    style={{ transform: CSS.Translate.toString(transform), transition }}
                    className={cn(
                        "relative flex shrink-0 items-center border-r border-border first:pl-3 md:first:pl-5",
                        shown && "bg-surface",
                        isDragging && "z-10 opacity-60",
                    )}
                >
                    <Link
                        to={actions.hrefOf(tab) ?? "#"}
                        draggable={false}
                        aria-current={front ? "page" : undefined}
                        className={cn(
                            "flex h-full max-w-64 items-center gap-2 pl-3 text-sm whitespace-nowrap -outline-offset-2 hover:text-text-primary",
                            front ? "text-text-primary" : "text-text-secondary",
                        )}
                    >
                        {signs.offline && <StatusDot tone="neutral" title={t("common:host.offline")} />}
                        <span className="truncate">{tab.name || tab.id}</span>
                        {project && <span className="truncate text-xs text-text-muted">{project}</span>}
                        <CountBadge count={signs.alerts} tone={signs.tone} label={t("layout:openAlerts", { count: signs.alerts })} />
                    </Link>
                    <Button
                        variant="ghost"
                        size="icon-xs"
                        aria-label={t("layout:hostTabs.closeOf", { host: tab.name || tab.id })}
                        onClick={() => actions.close([tab.id])}
                        className="mx-1 text-text-muted"
                    >
                        <X className="size-3.5!" />
                    </Button>
                </div>
            </ContextMenuTrigger>
            <ContextMenuContent>
                {wide && actions.open && !front && (
                    <>
                        <ContextMenuItem onSelect={() => actions.beside(tab)}>{t("layout:hostTabs.besideOf", { host: actions.open.name })}</ContextMenuItem>
                        <ContextMenuSeparator />
                    </>
                )}
                <ContextMenuItem disabled={at === 0} onSelect={() => move(tab.id, at - 1)}>
                    {t("layout:hostTabs.moveLeft")}
                </ContextMenuItem>
                <ContextMenuItem disabled={at === tabs.length - 1} onSelect={() => move(tab.id, at + 1)}>
                    {t("layout:hostTabs.moveRight")}
                </ContextMenuItem>
                <ContextMenuSeparator />
                <ContextMenuItem onSelect={() => actions.close([tab.id])}>{t("layout:hostTabs.close")}</ContextMenuItem>
                <ContextMenuItem disabled={others.length === 0} onSelect={() => actions.close(others)}>
                    {t("layout:hostTabs.closeOthers")}
                </ContextMenuItem>
                {last && <ContextMenuItem onSelect={actions.reopen}>{t("layout:hostTabs.reopen", { host: last.name })}</ContextMenuItem>}
            </ContextMenuContent>
        </ContextMenu>
    );
}
