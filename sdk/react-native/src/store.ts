import Native, { type StoreUpdate } from "./NativePatchPilot";

/**
 * A newer store build this device can install, or null. On Android, PatchPilot must know a newer production release
 * and Play must offer it to this device (a staged rollout may not have reached it). Rejects when the check fails.
 * Whether and when to prompt is the app's choice; nothing here forces an update.
 */
export function checkStoreUpdate(): Promise<StoreUpdate | null> {
  return Native.checkStoreUpdate();
}

/**
 * Starts Play's in-app update flow. "flexible" downloads in the background (call `completeStoreUpdate()` once it is
 * done) and resolves true when the user accepted; "immediate" is Play's full-screen flow. Always false on iOS: use
 * `openStore()` there.
 */
export function startStoreUpdate(type: "flexible" | "immediate"): Promise<boolean> {
  return Native.startStoreUpdate(type);
}

/** Installs a downloaded flexible update; Play restarts the app. Does nothing on iOS. */
export function completeStoreUpdate(): Promise<void> {
  return Native.completeStoreUpdate();
}

/**
 * Opens the app's store page: the Play listing on Android, the App Store page for `appStoreId` (the app's numeric
 * App Store ID, required on iOS) over the current screen on iOS. Resolves false when it can't.
 */
export function openStore(appStoreId?: string): Promise<boolean> {
  return Native.openStore(appStoreId ?? null);
}
