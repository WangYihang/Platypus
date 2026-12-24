import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import type { Command } from "./commandRank";
import { useLanguage, useT } from "@/i18n";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

const LEAST = 2;
const MOST = 6;

/** The sections of the guides that fit what is typed. The guides are loaded with the first search. */
export function useGuideCommands(typed: string, go: (href: string) => () => void): Command[] {
    const t = useT();
    const language = useLanguage();
    const query = typed.trim();
    const { data: find } = useQuery({
        queryKey: qk.guides(language),
        queryFn: async () => (await import("@/pages/help/finder")).guideFinder(language),
        enabled: query.length >= LEAST,
        staleTime: Infinity,
        meta: NOT_OF_PAGE,
    });
    return useMemo(
        () =>
            !find || query.length < LEAST
                ? []
                : find(query)
                      .slice(0, MOST)
                      .map(({ to, guide, heading }) => ({
                          id: `guide-${to}`,
                          group: t("layout:palette.guides"),
                          label: heading ?? guide,
                          hint: heading && guide,
                          run: go(to),
                      })),
        // go only changes with the shell around it.
        // oxlint-disable-next-line react/exhaustive-deps
        [find, query, t],
    );
}
