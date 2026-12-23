import type { ReactNode } from "react";
import { Locate, Minus, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

export const ZOOM_STEP = 1.8;

// ZoomButtons are in the corner of a picture that can be moved and zoomed.
// all names the button that brings everything back into sight.
export default function ZoomButtons({
    all,
    onZoom,
    onAll,
}: {
    all: string;
    onZoom: (factor: number) => void;
    onAll: () => void;
}) {
    const t = useT();
    return (
        <div className="absolute top-3 right-3 flex flex-col gap-1 [&>*]:bg-main">
            <ZoomButton label={t("common:zoom.in")} icon={<Plus />} onClick={() => onZoom(ZOOM_STEP)} />
            <ZoomButton label={t("common:zoom.out")} icon={<Minus />} onClick={() => onZoom(1 / ZOOM_STEP)} />
            <ZoomButton label={all} icon={<Locate />} onClick={onAll} />
        </div>
    );
}

function ZoomButton({ label, icon, onClick }: { label: string; icon: ReactNode; onClick: () => void }) {
    return (
        <Button variant="outline" size="icon-sm" aria-label={label} title={label} onClick={onClick}>
            {icon}
        </Button>
    );
}
