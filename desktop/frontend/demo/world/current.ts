import type { World } from "./contract";

/** The world that is open. Nothing that reads it as it loads may be loaded before use(). */
export let world: World;
export const use = (chosen: World) => {
    world = chosen;
};
