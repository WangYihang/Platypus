import { type Placed, linkPositions } from "./linkLayout";

self.onmessage = ({ data }: MessageEvent<Placed>) => self.postMessage(linkPositions(data));
