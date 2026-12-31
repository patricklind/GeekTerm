import { findIn } from "./find";

onmessage = (e: MessageEvent<{ lines: string[]; pattern: string }>) => postMessage(findIn(e.data.lines, e.data.pattern));
