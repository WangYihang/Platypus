import type { ReactNode } from "react";

import LanguageSelect from "@/components/LanguageSelect";
import { useT } from "@/i18n";

// CenteredPage is a narrow column in the middle of an empty page, for
// login and first setup. The language can be chosen there: Preferences
// need a login.
export default function CenteredPage({ children }: { children: ReactNode }) {
    const t = useT();
    return (
        <main className="flex min-h-screen items-center justify-center bg-main p-6 text-text-primary">
            <div className="w-110 max-w-full">
                {children}
                <div className="mt-4 flex justify-center">
                    <LanguageSelect size="sm" aria-label={t("common:language")} />
                </div>
            </div>
        </main>
    );
}
