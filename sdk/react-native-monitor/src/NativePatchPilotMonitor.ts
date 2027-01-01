import type { CodegenTypes, TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/** One stack frame in protocol form; it has a function, a file or both (monitor-v1, "Error"). */
export type FrameMessage = {
  function?: string;
  file?: string;
  line?: number;
  column?: number;
  inApp: boolean;
};

/** One exception in protocol form (monitor-v1, "Error"). */
export type ExceptionMessage = {
  type: string;
  message: string;
  language: string;
  frames: FrameMessage[];
};

/** Calls into the native monitor core (Kotlin on Android, Swift on iOS); calls before a successful start do nothing there. */
export interface Spec extends TurboModule {
  /** Starts the core once per process with sdk name "react-native" and this version; a first start resolves after the session names its bundle. */
  start(
    sendDebug: boolean,
    sdkVersion: string,
    accessibilityContext: boolean,
    integrations: ReadonlyArray<string>,
    runtime: CodegenTypes.UnsafeObject,
  ): Promise<boolean>;
  setConsent(consent: string): void;
  /** Attribute values are strings, numbers or booleans; the core drops anything else. */
  log(severity: string, body: string, attributes: CodegenTypes.UnsafeObject): void;
  addStep(body: string): void;
  addScreen(name: string): void;
  /** A tap on a label (never typed text), since U5. */
  addTap(target: string | null): void;
  /** A finished HTTP call for tracing (ADR-0045); status is -1 when no response came, failure is then set. */
  recordHttp(method: string, host: string | null, path: string, status: number, startMs: number, durationMs: number, failure: string | null): void;
  /** Synchronous, so a fatal error and its crashed session are on disk before the previous handler can end the process; always true. */
  captureException(exceptions: ExceptionMessage[], handled: boolean, mechanism: string, rawTrace: string | null, fatal: boolean): boolean;
  setUser(id: string | null): void;
  sendTestError(): void;
  flush(): void;
  /** Deletes this installation's records on the device now and on the server once it answers (monitor-v1 "delete"). */
  deleteData(): void;
  /** Allows or stops masked screenshots with errors (monitor-v1 "Screenshots"); the core still needs the build, console and consent to allow them. */
  setCapture(on: boolean): void;
}

export default TurboModuleRegistry.getEnforcing<Spec>("PatchPilotMonitor");
