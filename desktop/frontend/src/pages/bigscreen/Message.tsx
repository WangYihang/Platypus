import type { ReactNode } from "react";

import { useWallZoom } from "./wall";

/** A sentence in place of everything else. */
export default function Message({ children }: { children: ReactNode }) {
    const zoom = useWallZoom();
    return (
        <main data-wall className="fixed inset-0 flex items-center justify-center bg-rail px-8 text-center text-lg text-text-secondary" style={{ zoom }}>
            <div role="status" className="max-w-140 text-balance">
                <h1>{children}</h1>
            </div>
        </main>
    );
}
