// The system and the processor that the browser reports. Nothing of it is
// stored or sent. For the download page and the quick start.
const agent = navigator.userAgent;

/** "linux", "darwin", "windows", "android" and so on, "" on an iPhone or iPad, undefined when it is not known. */
export const system = /Android/.test(agent) ? "android" : /iPhone|iPad/.test(agent) || (/Mac/.test(agent) && navigator.maxTouchPoints > 1) ? ""
  : /Windows/.test(agent) ? "windows" : /Mac OS X/.test(agent) ? "darwin" : ["FreeBSD", "OpenBSD", "NetBSD", "Linux"].find((x) => agent.includes(x))?.toLowerCase();

/** "amd64", "arm64" or "386", "" when it is not known. */
export async function processor() {
  // Safari and Firefox on a Mac always say Intel, so that is no answer.
  const cpu = system === "darwin" ? "" : /aarch64|arm64/i.test(agent) ? "arm64" : /x86_64|Win64|x64|amd64/i.test(agent) ? "amd64" : /i[3-6]86/.test(agent) ? "386" : "";
  const more = await Promise.resolve((navigator as any).userAgentData?.getHighEntropyValues?.(["architecture", "bitness"])).catch(() => undefined);
  return (more?.bitness === "64" && { x86: "amd64", arm: "arm64" }[more.architecture as string]) || cpu;
}
