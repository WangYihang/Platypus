import { DndContext, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, verticalListSortingStrategy } from "@dnd-kit/sortable";

import { useDragSensors } from "@/lib/dnd";
import { type ServerProfile, reorderServers } from "@/lib/servers";

import SortableServerRow from "./SortableServerRow";

interface Props {
    profiles: ServerProfile[];
    activeId: string | null;
    onActivate: (profile: ServerProfile) => void;
    onCloseMenu: () => void;
}

// ServerRows are the saved servers in the switcher's menu, in an order that
// dragging changes.
export default function ServerRows({ profiles, activeId, onActivate, onCloseMenu }: Props) {
    const sensors = useDragSensors();

    const handleDragEnd = (e: DragEndEvent) => {
        const { active: from, over } = e;
        if (!over || from.id === over.id) return;
        const ids = profiles.map((p) => p.id);
        const fromIdx = ids.indexOf(String(from.id));
        const toIdx = ids.indexOf(String(over.id));
        if (fromIdx < 0 || toIdx < 0) return;
        reorderServers(arrayMove(ids, fromIdx, toIdx));
    };

    return (
        <DndContext sensors={sensors} onDragEnd={handleDragEnd}>
            <SortableContext items={profiles.map((p) => p.id)} strategy={verticalListSortingStrategy}>
                <div className="flex flex-col gap-0.5">
                    {profiles.map((p, i) => (
                        <SortableServerRow
                            key={p.id}
                            profile={p}
                            index={i}
                            active={p.id === activeId}
                            onActivate={() => onActivate(p)}
                            onCloseMenu={onCloseMenu}
                        />
                    ))}
                </div>
            </SortableContext>
        </DndContext>
    );
}
