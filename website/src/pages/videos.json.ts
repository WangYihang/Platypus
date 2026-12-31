import { videoList } from "../lib/films.ts";

export const GET = () => Response.json(videoList());
