import { answer, type Ask } from "./find";

onmessage = (e: MessageEvent<Ask>) => postMessage(answer(e.data));
