/** From here on a percentage of the CPU, memory or a disk is something to look
 *  at, everywhere in the UI. */
const HIGH_PERCENT = 80;

export const isHighUsage = (percent: number) => percent >= HIGH_PERCENT;

/** Whether a host uses much of anything, as far as it is known. */
export const usesMuch = ({ cpu = 0, memory = 0, disk = 0 }: { cpu?: number; memory?: number; disk?: number } = {}) =>
    [cpu, memory, disk].some(isHighUsage);

/** How full a disk is, counted as df and the alerts do: without the space kept
 *  for root. An agent before 2.11 does not say, so then of all there is. */
export const diskPercent = ({ used_percent, used_bytes = 0, total_bytes = 0 }: { used_percent?: number; used_bytes?: number; total_bytes?: number }) =>
    used_percent || (total_bytes ? (100 * used_bytes) / total_bytes : 0);
