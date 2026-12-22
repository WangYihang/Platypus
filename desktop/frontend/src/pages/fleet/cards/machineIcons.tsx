import { HelpCircle } from "lucide-react";

import { MACHINE_TYPES } from "@/pages/host/pills";

export function MachineTypeIcon({ type }: { type?: string }) {
    const meta = MACHINE_TYPES[type ?? ""];
    const Icon = meta?.Icon ?? HelpCircle;
    return <Icon className={meta ? "size-4 text-text-secondary" : "size-4 text-text-muted"} />;
}
