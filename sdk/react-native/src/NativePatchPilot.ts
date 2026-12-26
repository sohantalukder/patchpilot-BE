import type { TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/** What the last check did. `status` is one of the delivery statuses, "quarantined", "error" or "disabled". */
export type CheckResult = {
  status: string;
  updateId: string | null;
  error: string | null;
};

/** The SDK's view of this installation, for diagnostics. */
export type Status = {
  /** The update this process runs, or "embedded". */
  running: string;
  currentUpdateId: string | null;
  pendingUpdateId: string | null;
  generation: number;
  channel: string | null;
  runtimeId: string | null;
  installationId: string | null;
  quarantined: string[];
  lastError: string | null;
  /** Unix seconds of the last completed check. */
  lastCheck: number | null;
  /** Whether this installation sends update and session events. */
  telemetry: boolean;
};

/** A newer store build. priority (0-5) and stalenessDays come from Play and are null on iOS. */
export type StoreUpdate = {
  latestVersion: string;
  priority: number | null;
  stalenessDays: number | null;
};

export interface Spec extends TurboModule {
  check(): Promise<CheckResult>;
  getStatus(): Promise<Status>;
  markHealthy(): void;
  setTelemetryEnabled(enabled: boolean): void;
  checkStoreUpdate(): Promise<StoreUpdate | null>;
  /** "flexible" or "immediate". */
  startStoreUpdate(type: string): Promise<boolean>;
  completeStoreUpdate(): Promise<void>;
  openStore(appStoreId: string | null): Promise<boolean>;
}

export default TurboModuleRegistry.getEnforcing<Spec>("PatchPilot");
