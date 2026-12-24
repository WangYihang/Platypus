import { type ComponentType, type ReactNode, Suspense } from "react";

import { lazyPart } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

// What the page of a host has of mutes, with its code loaded when it is
// needed: that page is large already.

const waiting = <P extends object>(Part: (props: P) => ReactNode) =>
    function Waiting(props: P) {
        return (
            <Suspense fallback={null}>
                <Part {...props} />
            </Suspense>
        );
    };

const dialog = <P extends { onClose: () => void }>(load: () => Promise<{ default: ComponentType<P> }>) =>
    waiting(lazyPart(load, ({ onClose }) => ({ open: true, onOpenChange: (open) => !open && onClose() })));

export const HostMuted = waiting(lazyPart(withTexts(() => import("./HostMuted"), "alerts", "findings", "inventory")));
export const MuteDialog = dialog(withTexts(() => import("./MuteDialog"), "alerts", "findings", "inventory"));
export const MoveEndDialog = dialog(withTexts(() => import("./MoveEndDialog"), "alerts", "findings", "inventory"));
