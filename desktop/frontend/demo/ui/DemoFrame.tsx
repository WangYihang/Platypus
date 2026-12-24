import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useSyncExternalStore } from "react";
import { Link, Outlet } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import { setLanguage, useLanguage } from "@/i18n";

import { texts } from "../texts";
import { onChange } from "../world/changes";
import { world } from "../world/current";
import { install, nextStory, website } from "./addresses";

const LINK = "underline underline-offset-2 hover:text-text-primary";

/** The line above every page that says what this is. */
function DemoBar() {
    const lang = useLanguage();
    const text = texts(lang);
    const story = useSyncExternalStore(onChange, () => nextStory()?.to);
    return (
        <aside className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border bg-surface px-3 py-1.5 text-xs text-text-secondary" data-testid="demo-bar">
            <span className="hidden md:inline">{text.bar}</span>
            <span className="md:hidden">{text.barShort}</span>
            {story && (
                <Link to={story} className={LINK}>
                    {nextStory()?.text}
                </Link>
            )}
            <span className="flex gap-4 md:ml-auto">
                <a href={install(lang)} target="_blank" rel="noreferrer" className={LINK}>
                    {text.install}
                </a>
                <a href={website(lang)} target="_blank" rel="noreferrer" className={LINK}>
                    {text.website}
                </a>
            </span>
        </aside>
    );
}

const QUIET_MS = 200;

/** What is done in the terminal shows on the page at once, and not only when it asks again. */
function useFreshPages() {
    const client = useQueryClient();
    useEffect(() => {
        let timer: ReturnType<typeof setTimeout> | undefined;
        const stop = onChange(() => {
            clearTimeout(timer);
            timer = setTimeout(() => void client.invalidateQueries(), QUIET_MS);
        });
        return () => {
            clearTimeout(timer);
            stop();
        };
    }, [client]);
}

const isOther = (lang: string) => !lang.startsWith(world.language);
const [OWN, NAMES] = [world.language === "zh" ? "zh-CN" : "en-US", { "en-US": "en", "zh-CN": "zh" }] as const;

/** Another language is another world, and that begins anew. */
function OtherWorld() {
    const lang = useLanguage();
    const text = texts(lang);
    const open = () => {
        const url = new URL(location.href);
        url.searchParams.set("lang", NAMES[lang]);
        url.hash = "";
        location.assign(url);
    };
    return <ConfirmDialog open={isOther(lang)} onOpenChange={(stays) => stays || void setLanguage(OWN)} title={text.otherWorld} description={text.otherWorldText} confirmLabel={text.again} onConfirm={open} />;
}

/** The app below that line: its shell takes the height that is left, not that of the window. */
export default function DemoFrame() {
    useFreshPages();
    return (
        <div className="flex h-dvh flex-col overflow-hidden bg-main">
            <DemoBar />
            <OtherWorld />
            <div className="min-h-0 flex-1 overflow-auto *:h-full!">
                <Outlet />
            </div>
        </div>
    );
}
