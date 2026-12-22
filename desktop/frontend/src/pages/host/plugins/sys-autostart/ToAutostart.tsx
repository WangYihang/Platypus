import { Link } from "react-router-dom";

import type { AutostartKind } from "@/lib/api";

// ToAutostart leads from a live list to the stored inventory of what starts
// by itself.
export function ToAutostart({ kind }: { kind: AutostartKind }) {
    return (
        <Link
            to={`../autostart?kind=${kind}`}
            relative="path"
            className="text-xs text-text-secondary underline underline-offset-2 hover:text-text-primary"
        >
            What of this starts by itself
        </Link>
    );
}
