import type { CodegenTypes, TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/** A flag's variant and value: a boolean, number or string, and JSON text when `type` is "json". */
export type FlagMessage = {
  variant: string;
  type: string;
  value: CodegenTypes.UnsafeMixed;
};

/** The outcome of one native refresh. */
export type RefreshMessage = {
  status: string;
  revisionId: string | null;
  error: string | null;
};

/** The active revision after a switch; null means the embedded defaults. */
export type ChangeEvent = {
  revisionId: string | null;
};

/** Calls into the native data SDK (Kotlin on Android, Swift on iOS); every getter is one in-memory read there. */
export interface Spec extends TurboModule {
  getBool(key: string): Promise<boolean | null>;
  getInt(key: string): Promise<number | null>;
  getDouble(key: string): Promise<number | null>;
  getString(key: string): Promise<string | null>;
  /** The signed JSON text of a `json` value. */
  getJson(key: string): Promise<string | null>;
  flag(key: string, attributes: { [key: string]: string }): Promise<FlagMessage | null>;
  /** The local file path of a resource of the active revision. */
  resource(path: string): Promise<string | null>;
  revisionId(): Promise<string | null>;
  refresh(): Promise<RefreshMessage>;

  readonly onChange: CodegenTypes.EventEmitter<ChangeEvent>;
}

export default TurboModuleRegistry.getEnforcing<Spec>("PatchPilotData");
