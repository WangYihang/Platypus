import FilterToolbar from "@/components/FilterToolbar";
import type { Host } from "@/lib/api";
import { hostCounts } from "@/lib/time";

import BulkActionsMenu from "./bulk/BulkActionsMenu";
import TagFilterMenu from "./tags/TagFilterMenu";
import type { HostListFilter } from "./useHostListFilter";

interface Props {
    projectID: string;
    hosts: Host[] | null;
    filter: HostListFilter;
    placeholder: string;
    loading: boolean;
    onRefresh: () => void;
}

// HostsFilterToolbar is the Fleet host list toolbar the card and table
// views share: search, tag filter, bulk actions on the filtered hosts,
// and the host count.
export default function HostsFilterToolbar({ projectID, hosts, filter, placeholder, loading, onRefresh }: Props) {
    const { tagFilter, filterTags, filtered } = filter;
    return (
        <FilterToolbar
            search={{
                value: filter.query,
                onChange: filter.setQuery,
                placeholder,
                minWidth: 280,
            }}
            filters={
                <>
                    <TagFilterMenu
                        options={filter.allTags}
                        active={filterTags}
                        onToggle={tagFilter.toggle}
                        onClear={tagFilter.clear}
                    />
                    <BulkActionsMenu projectID={projectID} hosts={filtered} tags={filterTags} />
                </>
            }
            count={hostCountLabel(hosts, filtered, filterTags)}
            refreshLoading={loading}
            onRefresh={onRefresh}
        />
    );
}

function hostCountLabel(hosts: Host[] | null, filtered: Host[] | null, tags: readonly string[]): string {
    if (hosts === null) return "Loading…";
    const { online, pending } = hostCounts(hosts);
    const shown = tags.length > 0 ? `${filtered?.length ?? 0} of ` : "";
    return `${shown}${hosts.length} total · ${online} online${pending > 0 ? ` · ${pending} pending approval` : ""}`;
}
