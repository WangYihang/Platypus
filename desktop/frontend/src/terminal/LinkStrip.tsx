import { MonitorSmartphone, WifiOff } from "lucide-react";
import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Strip } from "@/share/ShareBar";
import { useT } from "@/i18n";

import type { LinkState } from "./terminals";

/** Most connections are back sooner. */
const SHOW_AFTER_MS = 600;

/** Why the terminal below stands still, though its shell runs. */
export default function LinkStrip({ link, onTake }: { link: LinkState; onTake: () => void }) {
    const t = useT();
    const [late, setLate] = useState(false);
    useEffect(() => {
        const timer = setTimeout(() => setLate(true), SHOW_AFTER_MS);
        return () => clearTimeout(timer);
    }, []);
    if (link.state === "away") {
        return late && <Strip className="bg-warning-soft" icon={<WifiOff className="text-warning" />}>{t("terminal:link.away")}</Strip>;
    }
    const take = () => {
        link.take();
        onTake();
    };
    return (
        <Strip className="bg-info-soft" icon={<MonitorSmartphone className="text-info" />} buttons={() => <Button size="sm" onClick={take}>{t("terminal:link.take")}</Button>}>
            {t("terminal:link.elsewhere")}
        </Strip>
    );
}
