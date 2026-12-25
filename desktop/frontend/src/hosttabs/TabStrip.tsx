import { Columns2 } from "lucide-react";
import { DndContext, type DragEndEvent, closestCenter } from "@dnd-kit/core";
import { SortableContext, horizontalListSortingStrategy } from "@dnd-kit/sortable";

import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useShell } from "@/layout/ProjectShell";
import { useDragSensors } from "@/lib/dnd";
import { useShownTab } from "@/lib/shownTab";
import { useT } from "@/i18n";

import Tab from "./Tab";
import { useHostTabs } from "./tabs";
import { useTabSigns } from "./useTabSigns";
import { useTabActions, useWideEnough } from "./useOpenHosts";

/** The open hosts, a tab for each. */
export default function TabStrip() {
    const t = useT();
    const { projects } = useShell();
    const { tabs, pair, move } = useHostTabs();
    const actions = useTabActions();
    const signs = useTabSigns(tabs);
    const wide = useWideEnough();
    const row = useShownTab<HTMLElement>(actions.open && `${actions.open.id} ${signs(actions.open.id).alerts}`);
    const sensors = useDragSensors();
    const onDragEnd = ({ active, over }: DragEndEvent) => {
        if (over && over.id !== active.id) move(String(active.id), tabs.findIndex((tab) => tab.id === over.id));
    };
    // The name of the project only where it tells hosts apart.
    const several = new Set(tabs.map((tab) => tab.projectID)).size > 1;
    const both = wide && !!actions.open && !!pair?.includes(actions.open.id);
    return (
        <div className="flex h-9 border-t border-border">
            <nav ref={row} aria-label={t("layout:hostTabs.label")} className="flex min-w-0 overflow-x-auto [scrollbar-width:none]">
                <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
                    <SortableContext items={tabs.map((tab) => tab.id)} strategy={horizontalListSortingStrategy}>
                        {tabs.map((tab, i) => (
                            <Tab
                                key={tab.id}
                                tab={tab}
                                at={i}
                                project={several ? projects.find((p) => p.id === tab.projectID)?.name : undefined}
                                signs={signs(tab.id)}
                                front={tab.id === actions.open?.id}
                                shown={tab.id === actions.open?.id || (both && !!pair?.includes(tab.id))}
                                actions={actions}
                                wide={wide}
                            />
                        ))}
                    </SortableContext>
                </DndContext>
            </nav>
            {wide && actions.open && tabs.length > 1 && <Beside both={both} actions={actions} />}
        </div>
    );
}

function Beside({ both, actions }: { both: boolean; actions: ReturnType<typeof useTabActions> }) {
    const t = useT();
    const { tabs } = useHostTabs();
    const look = "mr-8 ml-auto h-full shrink-0 rounded-none px-2 text-xs font-normal text-text-secondary";
    if (both) {
        return (
            <Button variant="ghost" size="sm" className={look} onClick={actions.alone}>
                <Columns2 />
                {t("layout:hostTabs.alone")}
            </Button>
        );
    }
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="sm" className={look}>
                    <Columns2 />
                    {t("layout:hostTabs.beside")}
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-50">
                <DropdownMenuLabel className="text-xs font-normal text-text-secondary">{t("layout:hostTabs.choose")}</DropdownMenuLabel>
                {tabs.filter((tab) => tab.id !== actions.open?.id).map((tab) => (
                    <DropdownMenuItem key={tab.id} onSelect={() => actions.beside(tab)}>
                        {tab.name}
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
