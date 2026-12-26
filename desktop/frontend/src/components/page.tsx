import { type ComponentType, Suspense } from "react";

import { type Namespace, withTexts } from "@/i18n";
import StateView from "./StateView";
import { lazyPart } from "./lazyPart";

// page is a route whose component comes in a chunk of its own, with its
// texts, and a spinner until they are there. handle.load lets fetchPages ask for the chunk
// before the route renders.
export function page(code: () => Promise<{ default: ComponentType }>, ...texts: Namespace[]) {
    const load = withTexts(code, ...texts);
    const Page = lazyPart(load);
    return {
        element: (
            <Suspense fallback={<StateView state="loading" />}>
                <Page />
            </Suspense>
        ),
        handle: { load },
    };
}
