import { useState } from "react";
import { Plus } from "lucide-react";
import { DndContext, DragEndEvent } from "@dnd-kit/core";
import {
    SortableContext,
    arrayMove,
    verticalListSortingStrategy,
} from "@dnd-kit/sortable";

import PageShell from "../components/PageShell";
import AddServerDialog from "../layout/AddServerDialog";
import SortableServerRow from "../layout/server-switcher/SortableServerRow";
import {
    useActiveServerId,
    useServerList,
} from "../layout/server-switcher/hooks";
import { switchServer } from "../lib/auth";
import {
    ServerProfile,
    reorderServers,
} from "../lib/servers";
import { useSortSensors } from "../lib/dnd";

import { Button } from "@/components/ui/button";
import StateView from "@/components/StateView";
import Card from "@/components/Card";
import { useT } from "@/i18n";

// The page of the saved servers, with the rows of the switcher. A click makes a server the
// active one and stays here, or goes to /login when not signed in there.
export default function Servers() {
    const t = useT();
    const profiles = useServerList();
    const activeId = useActiveServerId();
    const sensors = useSortSensors();
    const [addOpen, setAddOpen] = useState(false);

    const handleDragEnd = (e: DragEndEvent) => {
        const { active: from, over } = e;
        if (!over || from.id === over.id) return;
        const ids = profiles.map((p) => p.id);
        const fromIdx = ids.indexOf(String(from.id));
        const toIdx = ids.indexOf(String(over.id));
        if (fromIdx < 0 || toIdx < 0) return;
        reorderServers(arrayMove(ids, fromIdx, toIdx));
    };

    const onActivate = (profile: ServerProfile) => {
        // Fire-and-forget: switchServer updates the active session
        // pool; if a refresh token is missing the user lands on
        // /login via the auth handler. We don't navigate from here.
        void switchServer(profile.id);
    };

    return (
        <PageShell
            title={t("layout:nav.servers")}
            subtitle={t("layout:servers.subtitle")}
            actions={
                <Button size="sm" onClick={() => setAddOpen(true)}>
                    <Plus className="size-3.5" />
                    {t("layout:servers.addShort")}
                </Button>
            }
        >
            {profiles.length === 0 ? (
                <StateView state="empty"
                    title={t("layout:servers.empty")}
                    description={t("layout:servers.emptyHint")}
                />
            ) : (
                <Card flush>
                    <div className="flex flex-col gap-1 p-1.5">
                        <DndContext sensors={sensors} onDragEnd={handleDragEnd}>
                            <SortableContext
                                items={profiles.map((p) => p.id)}
                                strategy={verticalListSortingStrategy}
                            >
                                {profiles.map((p, i) => (
                                    <SortableServerRow
                                        key={p.id}
                                        profile={p}
                                        index={i}
                                        active={p.id === activeId}
                                        onActivate={() => onActivate(p)}
                                        onCloseMenu={() => {}}
                                    />
                                ))}
                            </SortableContext>
                        </DndContext>
                    </div>
                </Card>
            )}
            <AddServerDialog open={addOpen} onOpenChange={setAddOpen} />
        </PageShell>
    );
}
