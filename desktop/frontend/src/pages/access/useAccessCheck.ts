import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { type AccessCheck, type AccessTargetQuery, checkAccess } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

export interface CheckedText {
    /** The answer for an earlier text while the one for this text is on its way. */
    answer?: AccessCheck;
    /** Whether answer is about this text. */
    current: boolean;
    error: unknown;
    retry: () => unknown;
}

/** useAccessCheck asks the server about the text, a moment after the last
 *  change. */
export function useAccessCheck(text: string, target: AccessTargetQuery): CheckedText {
    const settled = useDebouncedValue(text, 300);
    const check = useQuery({
        queryKey: qk.accessCheck(target, settled),
        queryFn: () => checkAccess(settled, target),
        placeholderData: keepPreviousData,
        // What it says depends on the roles of now.
        gcTime: 0,
    });
    return {
        answer: check.data,
        current: settled === text && check.isSuccess && !check.isPlaceholderData,
        error: check.error,
        retry: check.refetch,
    };
}
