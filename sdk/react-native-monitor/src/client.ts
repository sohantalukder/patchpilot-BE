import type { ExceptionMessage, Spec } from "./NativePatchPilotMonitor";

/** The version reported as `sdk.version`; a test keeps it equal to package.json. */
export const VERSION = "0.1.0";

/** Whether records may leave the device. Saved across starts; "pending" until the app says otherwise. */
export type Consent = "pending" | "granted" | "refused";

export type Attributes = { [key: string]: string | number | boolean };

export type StartOptions = {
  /** Send from a debug build too. Off by default, so development runs stay off the console. */
  sendDebug?: boolean;
};

const CONSENTS: readonly string[] = ["pending", "granted", "refused"];

/** An Error and its `cause` chain, at most 8, in protocol form. Any other value becomes one "Error". */
function exceptions(error: unknown): ExceptionMessage[] {
  const list: ExceptionMessage[] = [];
  let e = error;
  do {
    list.push(e instanceof Error
      ? { type: e.name, message: e.message, language: "javascript" }
      : { type: "Error", message: String(e), language: "javascript" });
    e = e instanceof Error ? e.cause : undefined;
  } while (e != null && list.length < 8);
  return list;
}

/** The JavaScript API over one native module. */
export function createMonitor(native: Spec) {
  const log = (severity: string) => (body: string, attributes: Attributes = {}) => native.log(severity, body, attributes);
  return {
    /** Starts monitoring once, at the top of index.js. False when the embedded file is missing or invalid, or in a debug build without `sendDebug`. */
    start: (options: StartOptions = {}): Promise<boolean> => native.start(options.sendDebug ?? false, VERSION),

    setConsent(consent: Consent) {
      if (!CONSENTS.includes(consent)) throw new TypeError(`consent must be pending, granted or refused, not ${String(consent)}`);
      native.setConsent(consent);
    },

    log: { debug: log("debug"), info: log("info"), warning: log("warning"), error: log("error") },

    addStep: (body: string) => native.addStep(body),
    addScreen: (name: string) => native.addScreen(name),

    /** A handled error with its causes. The stack goes along as text; the core cuts it to 32 KiB. */
    captureError(error: unknown) {
      native.captureException(exceptions(error), true, "captured", error instanceof Error ? error.stack ?? null : null);
    },

    /** Errors carry this ID (stored hashed by the server) until it is set to null. */
    setUser: (id: string | null) => native.setUser(id),

    /** A handled `PatchPilotTestError`, sent at once, for the console's setup checklist. */
    sendTestError: () => native.sendTestError(),

    flush: () => native.flush(),
  };
}
