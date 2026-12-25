import type { ComponentProps } from "react";

import { cn } from "@/lib/cn";

/** Slider has no line of its own, only the knob: what is behind it is the line. */
function Slider({ className, ...props }: Omit<ComponentProps<"input">, "type">) {
    return (
        <input
            type="range"
            data-slot="slider"
            className={cn(
                "w-full cursor-pointer appearance-none rounded-sm bg-transparent outline-none focus-visible:ring-2 focus-visible:ring-ring",
                className,
            )}
            {...props}
        />
    );
}

export { Slider };
