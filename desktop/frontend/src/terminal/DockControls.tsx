import { ChevronDown, ChevronUp, Maximize2, Minimize2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { keyLabel } from "@/lib/shortcuts";
import { useT } from "@/i18n";

import { useTerminals } from "./terminals";

/** DockControls set how much of the page the dock takes, at the end of its row. */
export default function DockControls({ toggle }: { toggle: () => void }) {
    const t = useT();
    const { open, maximized, setMaximized } = useTerminals();
    const Size = maximized ? Minimize2 : Maximize2;
    const Arrow = open ? ChevronDown : ChevronUp;
    const keys = keyLabel("general.terminal");
    return (
        <>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-label={maximized ? t("terminal:restoreLong") : t("terminal:maximizeLong")}
                title={maximized ? t("terminal:restore") : t("terminal:maximize")}
                onClick={() => setMaximized(!maximized)}
            >
                <Size className="size-3.5!" />
            </Button>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-expanded={open}
                aria-label={open ? t("terminal:collapseLong") : t("terminal:expandLong")}
                title={open ? t("terminal:collapse", { keys }) : t("terminal:expand", { keys })}
                onClick={toggle}
            >
                <Arrow className="size-4!" />
            </Button>
        </>
    );
}
