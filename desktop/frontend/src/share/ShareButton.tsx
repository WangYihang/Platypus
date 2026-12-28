import { Eye, Users } from "lucide-react";

import CopyButton from "@/components/CopyButton";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";
import { listWords } from "@/lib/listWords";

import type { OwnShare } from "./owner";
import type { What } from "./ShareBar";

interface Props {
    what: What;
    share: OwnShare;
    /** Of the page that a guest opens. */
    link: string;
    className?: string;
    /** The popover is closed: the keyboard goes back to what is shared. */
    onDone: () => void;
}

/** Shares what is open, and says that it is shared and with how many. */
export default function ShareButton({ what, share: { shared, guests, tell }, link, className, onDone }: Props) {
    const t = useT();
    const count = guests.length;
    return (
        // In full screen, a popover would be behind what is shared.
        <Popover onOpenChange={(open) => { if (open && document.fullscreenElement) void document.exitFullscreen(); }}>
            <PopoverTrigger asChild>
                <Button variant={shared ? "outline" : "ghost"} size="xs" className={cn("h-7", !shared && "text-text-secondary", className)} data-testid="share">
                    <Users className="size-3.5!" />
                    <span className="max-md:sr-only">{!shared ? t("share:button.share") : count === 0 ? t("share:button.shared") : t("share:button.sharedWith", { count })}</span>
                    {count > 0 && <span aria-hidden className="md:hidden">{count}</span>}
                </Button>
            </PopoverTrigger>
            <PopoverContent
                align="end"
                className="w-96 space-y-3 text-sm"
                onCloseAutoFocus={(e) => {
                    e.preventDefault();
                    // Not from where the user clicked instead.
                    if (document.activeElement === document.body) onDone();
                }}
            >
                <h2 className="font-semibold">{t(`share:popover.title.${what}`)}</h2>
                <p className="text-text-secondary">{t(`share:popover.what.${what}`)}</p>
                <p className="text-text-secondary">{t(`share:popover.typing.${what}`)}</p>
                {shared && (
                    <div className="flex items-center gap-2">
                        <Input readOnly aria-label={t("share:popover.link")} value={link} className="h-8 font-mono text-xs" onFocus={(e) => e.target.select()} />
                        <CopyButton text={link} />
                    </div>
                )}
                {count > 0 && (
                    <p className="flex items-start gap-2 text-text-secondary">
                        <Eye className="mt-0.5 size-4 shrink-0" />
                        <span className="min-w-0 break-words">{t("share:owner.looksOn", { names: listWords(guests.map((g) => g.name)) })}</span>
                    </p>
                )}
                <div className="flex justify-end">
                    {shared ? (
                        <Button size="sm" variant="outline" onClick={() => tell({ type: "unshare" })}>{t("share:popover.stop")}</Button>
                    ) : (
                        <Button size="sm" onClick={() => tell({ type: "share" })}>{t("share:popover.start")}</Button>
                    )}
                </div>
            </PopoverContent>
        </Popover>
    );
}
