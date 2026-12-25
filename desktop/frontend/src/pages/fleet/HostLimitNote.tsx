import { Alert } from "@/components/ui/alert";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

// HostLimitNote tells somebody who sees only some hosts that there are others.
export default function HostLimitNote({ projectID }: { projectID: string }) {
    const t = useT();
    const { hostTags } = useAccess(projectID);
    if (hostTags.length === 0) return null;
    return <Alert>{t("common:hostLimit.note", { tags: hostTags.join(t("common:listComma")) })}</Alert>;
}
