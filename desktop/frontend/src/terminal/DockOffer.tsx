import StateView from "@/components/StateView";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

import NewTerminalButton from "./NewTerminalButton";

// DockOffer is the open dock without terminals: the offer to start one, or
// why the host takes none.
export default function DockOffer({ host, why }: { host: Host | undefined; why: string | undefined }) {
    const t = useT();
    return (
        <StateView
            state="empty"
            title={t("terminal:empty.title")}
            description={why ?? (host ? t("terminal:empty.host", { host: hostName(host) }) : t("terminal:empty.noHost"))}
            action={<NewTerminalButton labelled />}
        />
    );
}
