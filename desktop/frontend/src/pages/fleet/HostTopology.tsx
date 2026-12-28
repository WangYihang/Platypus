import { type ReactNode, useCallback, useMemo, useState } from "react";

import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import HostGraph from "@/components/topology/HostGraph";
import { useFollow } from "@/components/topology/useFollow";
import type { Hop } from "@/components/topology/hops";
import { endsOf, type HostTree, hostTree } from "@/components/topology/hostTree";
import LinkDetailPanel from "@/components/topology/LinkDetailPanel";
import MachineDetailPanel from "@/components/topology/MachineDetailPanel";
import type { Traffic } from "@/components/topology/quality";
import type { Told } from "@/components/topology/past/words";
import { useT } from "@/i18n";
import type { Project, TopologyLink, TopologySnapshot, TopologyTraffic } from "@/lib/api";
import { noneInLimit } from "@/lib/hostLimit";
import { counted } from "@/lib/nouns";
import { useAccess } from "@/lib/useAccess";
import { useTopology, useTopologyTraffic } from "@/pages/hooks/useTopology";

interface Props {
    project: Pick<Project, "id" | "slug">;
    /** The graph is part of a page that scrolls: the wheel zooms it only with
     *  ctrl or cmd, and one finger scrolls past it. */
    pageScrolls?: boolean;
    /** By host, behind whom each was last: where one that is offline is shown. */
    was?: ReadonlyMap<string, string>;
    /** The hosts whose last connection failed: see HostGraph. */
    failed?: ReadonlySet<string>;
    left?: ReadonlyMap<string, number>;
    /** What is told of it as it is now; below it, on a phone above. */
    below?: (tree: HostTree, hops: ReadonlyMap<string, Hop>) => ReactNode;
    /** Why a host is connected as it is, if that is known. */
    whyOf?: (host: string) => Told | undefined;
}

// HostTopology is the hosts as a graph, with how each is connected to the
// server, as large as what it is in. A host or a link opens its details.
export default function HostTopology({ project, pageScrolls = false, ...known }: Props) {
    const t = useT();
    const { data: snapshot, error, refetch } = useTopology(project.id);
    if (!snapshot) return <StateView state="loading" what={t("topology:graph.what")} error={error} onRetry={refetch} />;
    return (
        <div className="flex size-full flex-col">
            <InlineError error={error} className="m-3" />
            <Graph project={project} pageScrolls={pageScrolls} {...known} snapshot={snapshot} />
        </div>
    );
}

const keyOf = (l: TopologyLink) => `${l.a}|${l.b}`;

function trafficByHost({ mesh_nodes }: TopologySnapshot, traffic: TopologyTraffic | undefined): Map<string, Traffic> {
    const hosts = new Map(mesh_nodes.map((n) => [n.node_id, n.host_id]));
    return new Map((traffic?.links ?? []).map((l) => [hosts.get(l.node_id) ?? "", l]));
}

function Graph({ project, pageScrolls, was, failed, left, below, whyOf, snapshot }: Props & { pageScrolls: boolean } & { snapshot: TopologySnapshot }) {
    const t = useT();
    const [openHost, setOpenHost] = useState<string | null>(null);
    const [openLink, setOpenLink] = useState<string | null>(null);
    const tree = useMemo(() => hostTree(snapshot), [snapshot]);
    const calm = useFollow(tree, was);
    const { data: links } = useTopologyTraffic(project.id);
    const traffic = useMemo(() => trafficByHost(snapshot, links), [snapshot, links]);
    const showLink = useCallback((link: TopologyLink) => {
        setOpenHost(null);
        setOpenLink(keyOf(link));
    }, []);

    const access = useAccess(project.id);
    if (tree.hosts.length === 0) {
        return <StateView state="empty" {...(noneInLimit(access) ?? { title: t("topology:graph.none"), description: t("topology:graph.noneHint") })} />;
    }
    return (
        <>
            <div className="relative min-h-0 flex-1">
                <HostGraph
                    label={t("topology:graph.label", {
                        hosts: counted(t, "host", tree.hosts.length),
                        links: t("topology:graph.links", { count: snapshot.links.length }),
                    })}
                    tree={calm.tree}
                    places={calm.places}
                    news={calm.news}
                    failed={failed}
                    hops={calm.hops}
                    left={left}
                    chosen={openHost ?? undefined}
                    traffic={traffic}
                    trafficKnown={links?.known}
                    slug={project.slug}
                    pageScrolls={pageScrolls}
                    onOpenHost={setOpenHost}
                    onOpenLink={showLink}
                />
            </div>
            {below && <div className="shrink-0 max-md:order-first">{below(calm.tree, calm.hops)}</div>}
            <MachineDetailPanel
                slug={project.slug}
                tree={tree}
                host={tree.hosts.find((h) => h.id === openHost) ?? null}
                traffic={traffic.get(openHost ?? "")}
                why={openHost ? whyOf?.(openHost) : undefined}
                onOpenLink={showLink}
                onClose={() => setOpenHost(null)}
            />
            <OpenLink link={snapshot.links.find((l) => keyOf(l) === openLink) ?? null} tree={tree} hops={calm.hops} traffic={traffic} onClose={() => setOpenLink(null)} />
        </>
    );
}

interface OpenLinkProps {
    link: TopologyLink | null;
    tree: HostTree;
    hops: ReadonlyMap<string, Hop>;
    traffic: ReadonlyMap<string, Traffic>;
    onClose: () => void;
}

/** The details of a connection. What goes through a host is that of the one behind it. */
function OpenLink({ link, tree, hops, traffic, onClose }: OpenLinkProps) {
    const t = useT();
    const [a, b] = link ? endsOf(tree, link) : [];
    const behind = tree.hosts.find((h) => h.link && h.link === link)?.id ?? "";
    const server = t("topology:graph.server");
    const hidden = !!link?.through_another;
    return (
        <LinkDetailPanel
            link={link}
            ends={[a ?? (hidden ? t("topology:graph.another") : server), b ?? server]}
            through={a !== undefined || hidden}
            alone={hops.get(behind)?.ns}
            traffic={traffic.get(behind)}
            onClose={onClose}
        />
    );
}
