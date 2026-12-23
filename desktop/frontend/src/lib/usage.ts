/** From here on a percentage of the CPU, memory or a disk is something to look
 *  at, everywhere in the UI. */
const HIGH_PERCENT = 80;

export const isHighUsage = (percent: number) => percent >= HIGH_PERCENT;
