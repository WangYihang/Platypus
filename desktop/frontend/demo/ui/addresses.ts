import { world } from "../world/current";

const { project, at } = world.begin;
export const HOME = `/projects/${project}/overview`;
/** Where the story begins. */
export const STORY = `/projects/${project}/${at}`;

const WEBSITE = "https://platypus.execve.workers.dev";
export const website = (lang: string) => `${WEBSITE}/${lang.startsWith("zh") ? "zh/" : ""}`;
export const install = (lang: string) => `${website(lang)}docs/install/`;
