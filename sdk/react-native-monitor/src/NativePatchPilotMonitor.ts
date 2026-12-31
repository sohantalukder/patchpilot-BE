import type { CodegenTypes, TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/** One exception in protocol form, without frames (monitor-v1, "Records"). */
export type ExceptionMessage = {
  type: string;
  message: string;
  language: string;
};

/** Calls into the native monitor core (Kotlin on Android, Swift on iOS); calls before a successful start do nothing there. */
export interface Spec extends TurboModule {
  /** Starts the core once per process with sdk name "react-native" and this version. */
  start(sendDebug: boolean, sdkVersion: string): Promise<boolean>;
  setConsent(consent: string): void;
  /** Attribute values are strings, numbers or booleans; the core drops anything else. */
  log(severity: string, body: string, attributes: CodegenTypes.UnsafeObject): void;
  addStep(body: string): void;
  addScreen(name: string): void;
  captureException(exceptions: ExceptionMessage[], handled: boolean, mechanism: string, rawTrace: string | null): void;
  setUser(id: string | null): void;
  sendTestError(): void;
  flush(): void;
}

export default TurboModuleRegistry.getEnforcing<Spec>("PatchPilotMonitor");
