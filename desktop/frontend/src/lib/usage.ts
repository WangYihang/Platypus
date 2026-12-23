/** From here on a percentage of the CPU, memory or a disk is something to look
 *  at, everywhere in the UI. */
const HIGH_PERCENT = 80;

export const isHighUsage = (percent: number) => percent >= HIGH_PERCENT;

/** Whether a host uses much of anything, as far as it is known. */
export const usesMuch = ({ cpu = 0, memory = 0, disk = 0 }: { cpu?: number; memory?: number; disk?: number } = {}) =>
    [cpu, memory, disk].some(isHighUsage);
