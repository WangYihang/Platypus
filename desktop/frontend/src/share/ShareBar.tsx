import { Eye, Keyboard } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { cn } from "@/lib/cn";
import { listWords } from "@/lib/listWords";

import type { OwnShare, OwnerMessage } from "./owner";

/** What is shared, as the texts name it. */
export type What = "terminal" | "desktop";

/** So long after a bar appeared, no click can be one that was meant for what it covers. */
export const BUTTONS_WAIT_MS = 1000;

/** What the owner is told and asked above what they share. It takes no keyboard: the
 *  owner is typing. onDone gives it back after a click. */
export default function ShareBar({ what, share, onDone }: { what: What; share: OwnShare; onDone: () => void }) {
    const t = useT();
    const tell = (message: OwnerMessage) => {
        share.tell(message);
        onDone();
    };
    const typing = share.guests.find((g) => g.id === share.typing);
    const uninvited = share.guests.filter((g) => g.uninvited);
    return (
        <>
            {uninvited.length > 0 && (
                <Strip icon={<Eye />}>{t("share:owner.looksOn", { names: listWords(uninvited.map((g) => g.name)) })}</Strip>
            )}
            {typing && (
                <Strip key={`types ${typing.id}`} icon={<Keyboard className="text-info" />} className="bg-info-soft" buttons={(ready) => (
                    <Button size="sm" variant="outline" disabled={!ready} onClick={() => tell({ type: "take_back" })}>{t(`share:owner.takeBack.${what}`)}</Button>
                )}>
                    <Trans k={`share:owner.types.${what}`} parts={{ name: <strong className="font-medium">{typing.name}</strong> }} />
                </Strip>
            )}
            {share.guests.filter((g) => g.asks).map((g) => (
                <Strip key={`asks ${g.id}`} icon={<Keyboard className="text-info" />} className="bg-info-soft" buttons={(ready) => (
                    <>
                        <Button size="sm" variant="outline" disabled={!ready} onClick={() => tell({ type: "refuse", guest: g.id })}>{t("share:owner.refuse")}</Button>
                        <Button size="sm" disabled={!ready} onClick={() => tell({ type: "allow", guest: g.id })}>{t(`share:owner.allow.${what}`)}</Button>
                    </>
                )}>
                    <Trans k={`share:owner.asks.${what}`} parts={{ name: <strong className="font-medium">{g.name}</strong> }} />
                </Strip>
            ))}
        </>
    );
}

/** One line over the whole width. */
export function Strip({ icon, className, buttons, children }: { icon: ReactNode; className?: string; buttons?: (ready: boolean) => ReactNode; children: ReactNode }) {
    const [ready, setReady] = useState(false);
    useEffect(() => {
        const timer = setTimeout(() => setReady(true), BUTTONS_WAIT_MS);
        return () => clearTimeout(timer);
    }, []);
    return (
        <div role="status" className={cn("flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-border px-4 py-1.5 text-sm md:px-8 [&>svg]:size-4 [&>svg]:shrink-0", className)}>
            {icon}
            <span className="min-w-0 flex-1 basis-40 py-1 break-words">{children}</span>
            {buttons && <span className="ml-auto flex gap-2">{buttons(ready)}</span>}
        </div>
    );
}
