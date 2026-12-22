import { RotateCw } from "lucide-react";
import type { ComponentProps } from "react";

import { Button } from "@/components/ui/button";

type ButtonProps = ComponentProps<typeof Button>;

interface Props extends Pick<ButtonProps, "loading" | "onClick" | "disabled" | "title" | "variant" | "aria-label"> {
    label?: string;
    iconOnly?: boolean;
    "data-testid"?: string;
}

// RefreshButton loads the current view again, on every list and detail page.
export default function RefreshButton({ label = "Refresh", iconOnly = false, title = label, ...props }: Props) {
    return (
        <Button
            type="button"
            size={iconOnly ? "icon-sm" : "sm"}
            variant="outline"
            aria-label={iconOnly ? label : undefined}
            title={title}
            {...props}
        >
            <RotateCw />
            {!iconOnly && label}
        </Button>
    );
}
