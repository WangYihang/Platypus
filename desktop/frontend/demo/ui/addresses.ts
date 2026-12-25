import { world } from "../world/current";
import { fleet } from "../world/world";

const stories = world.stories.map((story) => ({ ...story, on: fleet.find((h) => h.facts.name === story.host)! }));
export const HOME = `/projects/${stories[0]!.on.project.id}/overview`;

/** The first story that the visitor has not solved yet, and where it begins. */
export function nextStory(): { text: string; to: string } | undefined {
    const story = stories.find(({ solved, on }) => !solved(on));
    return story && { text: story.text, to: `/projects/${story.on.project.id}/hosts/${story.on.id}/${story.page}` };
}

const WEBSITE = "https://platypus.execve.workers.dev";
export const website = (lang: string) => `${WEBSITE}/${lang.startsWith("zh") ? "zh/" : ""}`;
export const install = (lang: string) => `${website(lang)}docs/install/`;
