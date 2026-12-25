import { Link } from "react-router-dom";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { useAccess } from "@/lib/useAccess";

// ServerOff says that a switch of the server keeps a project's from working.
export default function ServerOff({ children }: { children: string }) {
    const t = useT();
    const admin = useAccess().can("admin:settings");
    return (
        <Alert
            tone="warning"
            action={
                admin && (
                    <Button asChild size="sm" variant="outline">
                        <Link to="/admin/settings">{t("common:serverSettings")}</Link>
                    </Button>
                )
            }
        >
            {children}
        </Alert>
    );
}
