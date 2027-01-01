import { Platform } from "react-native";

import Native from "./NativePatchPilotMonitor";
import { createMonitor } from "./client";

export type { Attributes, Consent, StartOptions } from "./client";

const rn = (Platform.constants as { reactNativeVersion?: { major: number; minor: number; patch: number } }).reactNativeVersion;

export const Monitor = createMonitor(Native, globalThis, rn ? `${rn.major}.${rn.minor}.${rn.patch}` : "");
