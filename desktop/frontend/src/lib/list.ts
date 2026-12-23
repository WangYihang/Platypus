/** A list with at least one entry. */
export type NonEmpty<T> = readonly [T, ...T[]];

/** The entry at i of a list that is known to have one there. */
export function nth<T>(list: ArrayLike<T>, i: number): T {
    const entry = list[i];
    // i18n-ignore: a mistake in the code
    if (entry === undefined) throw new RangeError(`no entry ${i} in a list of ${list.length}`);
    return entry;
}

/** The entry of a list that has just one. */
export const only = <T>(list: readonly T[]): T | undefined => (list.length === 1 ? list[0] : undefined);
