import type { Spec } from "./NativePatchPilotData";

/** The variant a flag serves on this device and its value (a bool, number, string or decoded JSON). */
export type FlagValue = {
  variant: string;
  value: unknown;
};

/** What a refresh found: `data_available`, `withdrawn`, `no_update`, `temporarily_unavailable` or `error`. */
export type RefreshResult = {
  status: string;
  revisionId: string | null;
  /** The failure class when `status` is "error". */
  error: string | null;
};

/** Flag attributes; they never leave the device. */
export type FlagContext = { [key: string]: string };

export type Subscription = { remove(): void };

/** The JavaScript API over one native module. Values come from the active signed revision, then the embedded defaults, then null. */
export function createClient(native: Spec) {
  return {
    getBool: (key: string) => native.getBool(key),
    getInt: (key: string) => native.getInt(key),
    getDouble: (key: string) => native.getDouble(key),
    getString: (key: string) => native.getString(key),

    /** The decoded `json` value for key, or null when absent. */
    async getJson(key: string): Promise<unknown> {
      const text = await native.getJson(key);
      return text == null ? null : JSON.parse(text);
    },

    /** Evaluates flag key on the device. Null while no signed revision defines it, so the app picks its own default. */
    async flag(key: string, context: FlagContext = {}): Promise<FlagValue | null> {
      const m = await native.flag(key, context);
      if (m == null) return null;
      return { variant: m.variant, value: m.type === "json" ? JSON.parse(m.value as string) : m.value };
    },

    /** The local file path of a resource of the active revision, or null. Show SVG with an image decoder, never a web view. */
    resource: (path: string) => native.resource(path),

    /** The active revision ID, or null while the embedded defaults are in use. */
    revisionId: () => native.revisionId(),

    /** Checks for new signed data and switches to it when it all verifies. Never rejects for network or verification failures. */
    refresh: (): Promise<RefreshResult> => native.refresh(),

    /** Calls listener with the active revision ID each time the values switch (null: back to the embedded defaults). */
    addChangeListener(listener: (revisionId: string | null) => void): Subscription {
      return native.onChange((e) => listener(e.revisionId));
    },
  };
}
