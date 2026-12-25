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

export interface Spec extends TurboModule {
  check(): Promise<CheckResult>;
  getStatus(): Promise<Status>;
  markHealthy(): void;
  setTelemetryEnabled(enabled: boolean): void;
}

export default TurboModuleRegistry.getEnforcing<Spec>("PatchPilot");
