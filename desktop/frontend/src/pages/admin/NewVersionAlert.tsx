import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useLanguage, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getNewVersion, hideNewVersion } from "@/lib/api";
import { websiteGuideURL } from "@/lib/guideLinks";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

// NewVersionAlert tells that a newer version of the server is out. When that
// is not known it says nothing.
export default function NewVersionAlert() {
    const t = useT();
    const lang = useLanguage();
    const qc = useQueryClient();
    const { data } = useQuery({ queryKey: qk.newVersion(), queryFn: getNewVersion, retry: false });
    const hide = useMutation({
        mutationFn: hideNewVersion,
        onSuccess: () => qc.invalidateQueries({ queryKey: qk.newVersion() }),
        onError: (e) => toast.error(t("admin:newVersion.hideFailed", { error: humanizeError(e) })),
    });
    if (!data?.version) return null;
    const link = (href: string) => <a href={href} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2" />;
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
                    news: link(`https://github.com/WangYihang/Platypus/releases/tag/${data.version}`),
                    // Of the new version, which Help does not have.
                    guide: link(websiteGuideURL(lang, "upgrading")),
                }}
            />
        </Alert>
    );
}
