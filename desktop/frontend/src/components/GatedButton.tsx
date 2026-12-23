import type { ComponentProps } from "react";

import { Button } from "@/components/ui/button";

// GatedButton is a button that is disabled while there is a reason why, and
// says it.
export default function GatedButton({ why, ...button }: ComponentProps<typeof Button> & { why?: string }) {
    if (!why) return <Button {...button} />;
    return (
        // A disabled button has no tooltip of its own.
        <span title={why} className="inline-flex">
            <Button {...button} disabled />
        </span>
    );
}
