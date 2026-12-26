import { Platform } from "react-native";

import Native, { type CheckResult, type Status, type StoreUpdate } from "./NativePatchPilot";

export type { CheckResult, Status, StoreUpdate };
export { checkStoreUpdate, completeStoreUpdate, openStore, startStoreUpdate } from "./store";

/**
 * Asks the delivery API for an update. A verified update is downloaded and staged for the next cold start; the
 * running app never changes under the user. Never rejects: problems come back as `status: "error"`.
 */
export function checkForUpdate(): Promise<CheckResult> {
  return Native.check();
}

/** What the SDK runs and remembers, for a diagnostics screen or support. */
export function getStatus(): Promise<Status> {
  return Native.getStatus();
}

/**
 * Call once the app's first screen works. If the app keeps running for the next 5 seconds, a newly started update
 * becomes the one to keep. An update that starts twice without this call is set aside and the app goes back to the
 * last good bundle.
 */
export function markHealthy(): void {
  Native.markHealthy();
}

/**
 * Turns update and session events on or off for this installation, for example after asking the user. Events are
 * sent only if the build was embedded with `--telemetry`; turning them off also deletes events not yet sent.
 */
export function setTelemetryEnabled(enabled: boolean): void {
  Native.setTelemetryEnabled(enabled);
}

/** True on platforms the SDK supports. */
export const isSupported = Platform.OS === "android" || Platform.OS === "ios";
