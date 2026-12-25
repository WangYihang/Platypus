import { PageBody } from "@/components/PageShell";
import Section from "@/components/Section";
import { Alert } from "@/components/ui/alert";
import { useCurrentProject } from "@/layout/ProjectShell";
import { useAlertChannels } from "@/lib/queries/alerts";
import { useT, word } from "@/i18n";

import ChannelTable from "./ChannelTable";
import TellsOf from "./TellsOf";

// AlertChannelsPage is where alerts can be sent, for admins.
export default function AlertChannelsPage() {
    const t = useT();
    const project = useCurrentProject();
    return (
        <PageBody>
            <Alert title={t("alerts:channels.how")}>
                <ul className="list-disc pl-4">
                    <li>{t("alerts:channels.byRule")}</li>
                    <li>{t("alerts:channels.otherEvents")}</li>
                    <li>{t("alerts:channels.howOften")}</li>
                    <li>{t("alerts:channels.over")}</li>
                    <li>{t("alerts:channels.retries")}</li>
                </ul>
            </Alert>
            <ChannelTable projectID={project.id} />
            <ServerChannels projectID={project.id} />
        </PageBody>
    );
}

function ServerChannels({ projectID }: { projectID: string }) {
    const t = useT();
    const channels = useAlertChannels(projectID).data?.server_channels;
    if (!channels?.length) return null;
    return (
        <Section title={t("alerts:serverChannels.title")}>
            <p className="mb-2 text-sm text-text-secondary">{t("alerts:serverChannels.inProject")}</p>
            <ul className="grid gap-1.5 text-sm">
                {channels.map((c, i) => (
                    <li key={i}>
                        {c.name} <span className="text-text-secondary">· {word("alerts:channelKind", c.kind)}</span>
                        <TellsOf channel={c} />
                    </li>
                ))}
            </ul>
        </Section>
    );
}
