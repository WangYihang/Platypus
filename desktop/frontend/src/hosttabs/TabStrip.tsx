import { DndContext, type DragEndEvent, closestCenter } from "@dnd-kit/core";
import { SortableContext, horizontalListSortingStrategy } from "@dnd-kit/sortable";

import { useShell } from "@/layout/ProjectShell";
import { useDragSensors } from "@/lib/dnd";
import { useShownTab } from "@/lib/shownTab";
import { useT } from "@/i18n";

import Tab from "./Tab";
import { useHostTabs } from "./tabs";
import { useTabSigns } from "./useTabSigns";
import { useTabActions } from "./useOpenHosts";

/** The open hosts, a tab for each. */
export default function TabStrip() {
    const t = useT();
    const { projects } = useShell();
    const { tabs, move } = useHostTabs();
    const actions = useTabActions();
    const signs = useTabSigns(tabs);
    const row = useShownTab<HTMLElement>(actions.open && `${actions.open.id} ${signs(actions.open.id).alerts}`);
    const sensors = useDragSensors();
    const onDragEnd = ({ active, over }: DragEndEvent) => {
        if (over && over.id !== active.id) move(String(active.id), tabs.findIndex((tab) => tab.id === over.id));
    };
    // The name of the project only where it tells hosts apart.
    const several = new Set(tabs.map((tab) => tab.projectID)).size > 1;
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
                                actions={actions}
                            />
                        ))}
                    </SortableContext>
                </DndContext>
            </nav>
        </div>
    );
}
