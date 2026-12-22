import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";

interface Props {
    label: string;
    icon: ReactNode;
    disabled?: boolean;
    loading?: boolean;
    onClick: () => void;
}

// IconButton is a row's button without room for a word.
export default function IconButton({ label, icon, ...button }: Props) {
    return (
        <Button type="button" size="icon-sm" variant="ghost" aria-label={label} title={label} {...button}>
            {icon}
        </Button>
    );
}
