import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import WebsiteGuideLink from "@/components/WebsiteGuideLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getNewVersion, hideNewVersion } from "@/lib/api";
import { GITHUB_URL } from "@/lib/siteLinks";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

// NewVersionAlert tells that a newer version of the server is out. When that
// is not known it says nothing.
export default function NewVersionAlert() {
    const t = useT();
    const qc = useQueryClient();
    const { data } = useQuery({ queryKey: qk.newVersion(), queryFn: getNewVersion, retry: false });
    const hide = useMutation({
        mutationFn: hideNewVersion,
        onSuccess: () => qc.invalidateQueries({ queryKey: qk.newVersion() }),
        onError: (e) => toast.error(t("admin:newVersion.hideFailed", { error: humanizeError(e) })),
    });
    if (!data?.version) return null;
    return (
        <Alert
            tone={data.security ? "danger" : "info"}
            title={t("admin:newVersion.title", { version: data.version })}
            action={
                <Button variant="outline" size="sm" disabled={hide.isPending} onClick={() => hide.mutate(data.version)}>
                    {t("admin:newVersion.hide")}
                </Button>
            }
        >
            {data.security && <p>{t("admin:newVersion.security")}</p>}
            <Trans
                k="admin:newVersion.links"
                parts={{
                    news: <a href={`${GITHUB_URL}/releases/tag/${data.version}`} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2" />,
                    guide: <WebsiteGuideLink guide="upgrade" version={data.version} />,
                }}
            />
        </Alert>
    );
}
