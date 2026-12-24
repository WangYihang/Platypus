import { PROJECT } from "../world/world";

export const HOME = `/projects/${PROJECT}/overview`;
/** Where the story begins. */
export const STORY = `/projects/${PROJECT}/hosts/host-files-01/usage`;

const WEBSITE = "https://platypus.execve.workers.dev";
export const website = (lang: string) => `${WEBSITE}/${lang.startsWith("zh") ? "zh/" : ""}`;
export const install = (lang: string) => `${website(lang)}docs/install/`;
