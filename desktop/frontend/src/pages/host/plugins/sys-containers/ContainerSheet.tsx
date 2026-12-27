import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useT } from "@/i18n";
import type { Container } from "@/lib/api";

import { HostActionButton } from "../../HostContext";
import ContainerLogView from "./ContainerLogView";
import { ContainerState, RUNTIME_LABEL } from "./containerColumns";
import { type ContainerActions, actionsFor, nameOf } from "./useContainerActions";

interface Props {
    projectID: string;
    hostID: string;
    container: Container;
    actions: ContainerActions;
    close: () => void;
}

// ContainerSheet is the log of one container, with the buttons that a look
// at it may lead to.
export default function ContainerSheet({ projectID, hostID, container: c, actions, close }: Props) {
    const t = useT();
    const acting = actions.acting(c.id);
    return (
        <Sheet open onOpenChange={(open) => !open && close()}>
            <SheetContent side="right" className="w-full gap-3 p-4 sm:max-w-3xl md:p-6">
                <SheetHeader className="p-0 pr-8">
                    <SheetTitle className="wrap-anywhere">{nameOf(c)}</SheetTitle>
                    <SheetDescription className="wrap-anywhere">
                        {c.image || c.id.slice(0, 12)} · {RUNTIME_LABEL[c.runtime]}
                    </SheetDescription>
                </SheetHeader>
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <ContainerState container={c} acting={acting} />
                    <div className="flex gap-2">
                        {actionsFor(c).map((action) => (
                            <HostActionButton
                                key={action}
                                needs="hosts:exec"
                                size="sm"
                                variant={action === "start" ? "default" : "outline"}
                                loading={!!acting}
                                onClick={() => actions.run(c, action)}
                            >
                                {t(`collected:containers.actions.${action}`)}
                            </HostActionButton>
                        ))}
                    </div>
                </div>
                <ContainerLogView projectID={projectID} hostID={hostID} container={c} />
            </SheetContent>
        </Sheet>
    );
}
