import { EyeOff } from "lucide-react";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";
import StateView from "@/components/StateView";
import { useT } from "@/i18n";

import type { HostView } from "../views";
import LookOnlyOff from "./LookOnlyOff";

// RefusedView stands in for a view that the host refuses: an old link leads to it.
export default function RefusedView({ view, os, href }: { view: HostView; os?: string; href: string }) {
    const t = useT();
    // Another system would show it.
    const notYet = view.lookOnlyRefuses !== true && os === "windows";
    return (
        <div data-testid="refused-view">
            <StateView
                state="empty"
                icon={<EyeOff />}
                title={t(notYet ? "lookOnly:view.notYet" : "lookOnly:view.title", { view: view.title })}
                description={
                    <div className="grid gap-4">
                        <p>{t(notYet ? "lookOnly:view.notYetWhy" : "lookOnly:view.why")}</p>
                        <LookOnlyOff os={os} />
                    </div>
                }
                action={
                    <Button asChild size="sm" variant="outline">
                        <Link to={href}>{t("host:noView.goToInfo")}</Link>
                    </Button>
                }
            />
        </div>
    );
}
