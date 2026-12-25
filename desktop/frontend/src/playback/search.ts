/** How many of the items, which are in the order of their time, begin until ms. */
export function countUntil<T>(items: readonly T[], timeOf: (item: T) => number, ms: number): number {
    let low = 0;
    for (let high = items.length; low < high; ) {
        const middle = (low + high) >> 1;
        if (timeOf(items[middle]!) <= ms) low = middle + 1;
        else high = middle;
    }
    return low;
}
