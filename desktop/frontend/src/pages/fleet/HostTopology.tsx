import { useCallback, useMemo, useState } from "react";

import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import HostGraph from "@/components/topology/HostGraph";
import { endsOf, hostTree } from "@/components/topology/hostTree";
import LinkDetailPanel from "@/components/topology/LinkDetailPanel";
import MachineDetailPanel from "@/components/topology/MachineDetailPanel";
import type { Traffic } from "@/components/topology/quality";
import { useT } from "@/i18n";
import type { Project, TopologyLink, TopologySnapshot, TopologyTraffic } from "@/lib/api";
import { counted } from "@/lib/nouns";
import { useTopology, useTopologyTraffic } from "@/pages/hooks/useTopology";

interface Props {
    project: Pick<Project, "id" | "slug">;
    /** The graph is part of a page that scrolls: the wheel zooms it only with
     *  ctrl or cmd, and one finger scrolls past it. */
    pageScrolls?: boolean;
}

// HostTopology is the hosts as a graph, with how each is connected to the
// server, as large as what it is in. A host or a link opens its details.
export default function HostTopology({ project, pageScrolls = false }: Props) {
    const t = useT();
    const { data: snapshot, error, refetch } = useTopology(project.id);
    if (!snapshot) return <StateView state="loading" what={t("topology:graph.what")} error={error} onRetry={refetch} />;
    return (
        <div className="flex size-full flex-col">
            <InlineError error={error} className="m-3" />
            <Graph project={project} pageScrolls={pageScrolls} snapshot={snapshot} />
        </div>
    );
}

const keyOf = (l: TopologyLink) => `${l.a}|${l.b}`;

function trafficByHost({ mesh_nodes }: TopologySnapshot, traffic: TopologyTraffic | undefined): Map<string, Traffic> {
    const hosts = new Map(mesh_nodes.map((n) => [n.node_id, n.host_id]));
    return new Map((traffic?.links ?? []).map((l) => [hosts.get(l.node_id) ?? "", l]));
}

/** The traffic of a host is that of its link to the server. */
function trafficOf({ mesh_nodes }: TopologySnapshot, { a, b }: TopologyLink, traffic: Map<string, Traffic>) {
    const ends = mesh_nodes.filter((n) => n.node_id === a || n.node_id === b);
    const host = ends.some((n) => n.kind === "self") && ends.find((n) => n.kind === "agent")?.host_id;
    return host ? traffic.get(host) : undefined;
}

function Graph({ project, pageScrolls, snapshot }: Required<Props> & { snapshot: TopologySnapshot }) {
    const t = useT();
    const [openHost, setOpenHost] = useState<string | null>(null);
    const [openLink, setOpenLink] = useState<string | null>(null);
    const tree = useMemo(() => hostTree(snapshot), [snapshot]);
    const { data: links } = useTopologyTraffic(project.id);
    const traffic = useMemo(() => trafficByHost(snapshot, links), [snapshot, links]);
    const showLink = useCallback((link: TopologyLink) => {
        setOpenHost(null);
        setOpenLink(keyOf(link));
    }, []);

    if (tree.hosts.length === 0) {
        return <StateView state="empty" title={t("topology:graph.none")} description={t("topology:graph.noneHint")} />;
    }
    const link = snapshot.links.find((l) => keyOf(l) === openLink) ?? null;
    const [a, b] = link ? endsOf(tree, link) : [];
    const server = t("topology:graph.server");
    return (
        <>
            <div className="relative min-h-0 flex-1">
                <HostGraph
                    label={t("topology:graph.label", {
                        hosts: counted(t, "host", tree.hosts.length),
                        links: t("topology:graph.links", { count: snapshot.links.length }),
                    })}
                    tree={tree}
                    traffic={traffic}
                    slug={project.slug}
                    pageScrolls={pageScrolls}
                    onOpenHost={setOpenHost}
                    onOpenLink={showLink}
                />
            </div>
            <MachineDetailPanel
                slug={project.slug}
                tree={tree}
                host={tree.hosts.find((h) => h.id === openHost) ?? null}
                traffic={traffic.get(openHost ?? "")}
                onOpenLink={showLink}
                onClose={() => setOpenHost(null)}
            />
            <LinkDetailPanel
                link={link}
                ends={[a ?? server, b ?? server]}
                traffic={link ? trafficOf(snapshot, link, traffic) : undefined}
                onClose={() => setOpenLink(null)}
            />
        </>
    );
}
