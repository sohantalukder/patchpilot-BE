import Native from "./NativePatchPilotMonitor";
import { createMonitor } from "./client";

export type { Attributes, Consent, StartOptions } from "./client";

export const Monitor = createMonitor(Native);
