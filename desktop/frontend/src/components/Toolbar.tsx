import type { ReactNode } from "react";

interface Props {
    left?: ReactNode;
    right?: ReactNode;
}

// Toolbar is the row above a list: search and filters on the left, refresh
// and actions on the right.
export default function Toolbar({ left, right }: Props) {
    return (
        <div className="flex flex-wrap items-center gap-2">
            <div className="flex min-w-0 grow flex-wrap items-center gap-2">{left}</div>
            {right && <div className="flex flex-wrap items-center gap-2">{right}</div>}
        </div>
    );
}
