import { Suspense } from "react";

import { lazyPart } from "@/components/lazyPart";
import { useShortcuts } from "@/lib/shortcuts";

import { useHostTabs } from "./tabs";
import { useTabActions } from "./useOpenHosts";

// It brings drag and drop, and most people work on one host at a time.
const TabStrip = lazyPart(() => import("./TabStrip"));

/** The row of the open hosts below the pages of the project. Without tabs there is none. */
export default function HostTabs() {
    const used = useHostTabs((s) => s.tabs.length > 0);
    return (
        used && (
            <Suspense fallback={<div className="h-9 border-t border-border" />}>
                <TabKeys />
                <TabStrip />
            </Suspense>
        )
    );
}

function TabKeys() {
    const { open, step, closeFront } = useTabActions();
    const inDialog = () => document.querySelector("[data-aria-hidden=true]") !== null;
    useShortcuts({
        "tabs.previous": () => !inDialog() && step(-1),
        "tabs.next": () => !inDialog() && step(1),
        "tabs.close": open && ((e) => e.repeat || closeFront()),
    });
    return null;
}
