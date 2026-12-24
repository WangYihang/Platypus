import type { ReactNode } from "react";

import LanguageSelect from "@/components/LanguageSelect";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

// CenteredPage is a narrow column in the middle of an empty page, for
// login and first setup. The language can be chosen there: Preferences
// need a login.
export default function CenteredPage({ wide = false, children }: { wide?: boolean; children: ReactNode }) {
    const t = useT();
    return (
        <main className="flex min-h-screen items-center justify-center bg-main p-6 text-text-primary">
            <div className={cn("max-w-full", wide ? "w-180" : "w-110")}>
                {children}
                <div className="mt-4 flex justify-center">
                    <LanguageSelect size="sm" aria-label={t("common:language")} />
                </div>
            </div>
        </main>
    );
}
