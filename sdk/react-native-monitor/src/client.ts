import type { ExceptionMessage, FrameMessage, Spec } from "./NativePatchPilotMonitor";

/** The version reported as `sdk.version`; a test keeps it equal to package.json. */
export const VERSION = "0.1.0";

/** Whether records may leave the device. Saved across starts; "pending" until the app says otherwise. */
export type Consent = "pending" | "granted" | "refused";

export type Attributes = { [key: string]: string | number | boolean };

export type StartOptions = {
  /** Send from a debug build too. Off by default, so development runs stay off the console. */
  sendDebug?: boolean;
  /**
   * Send the device's accessibility settings (font scale, bold text, reduced motion, screen reader and others) with each error. Off
   * unless you turn it on, because screen-reader use can reveal a disability.
   */
  accessibilityContext?: boolean;
};

/** What this wrapper turns on, sent as the SDK's integrations. */
export const INTEGRATIONS = ["errorUtils", "promiseRejections", "bundleCode"] as const;

type Handler = (error: unknown, isFatal?: boolean) => void;

/** The parts of React Native's global scope the uncaught handlers use; tests pass fakes. */
export type Runtime = {
  fetch?: (input: string | { url: string }, init?: unknown) => Promise<{ status: number }>;
  ErrorUtils?: { getGlobalHandler(): Handler | undefined; setGlobalHandler(handler: Handler): void };
  HermesInternal?: {
    enablePromiseRejectionTracker?(options: {
      allRejections: boolean;
      onUnhandled: (id: number, rejection: unknown) => void;
      onHandled: (id: number) => void;
    }): void;
    getRuntimeProperties?(): Record<string, string | undefined>;
  };
  __DEV__?: boolean;
};

/** The React Native runtime context: React Native's version, the JavaScript engine and its version, and the build mode. */
export function runtimeContext(runtime: Runtime, reactNativeVersion: string): Record<string, string> {
  const out: Record<string, string> = { name: "react-native", mode: runtime.__DEV__ ? "debug" : "release" };
  if (reactNativeVersion) out.version = reactNativeVersion;
  if (runtime.HermesInternal) {
    out.engine = "hermes";
    const v = runtime.HermesInternal.getRuntimeProperties?.()?.["OSS Release Version"];
    if (v) out.engineVersion = v;
  } else {
    out.engine = "jsc";
  }
  return out;
}

/** How serious a message is (since S6). */
export type Level = "debug" | "info" | "warning" | "error" | "fatal";
const LEVELS: readonly Level[] = ["debug", "info", "warning", "error", "fatal"];

/** A custom metric's unit (since S8). */
export type MetricUnit = "none" | "ms" | "s" | "byte" | "kb" | "mb" | "percent" | "count";
const METRIC_UNITS: readonly MetricUnit[] = ["none", "ms", "s", "byte", "kb", "mb", "percent", "count"];

/** What a file the app attaches may be (since S6). */
export type FileType = "text/plain" | "application/json" | "image/png" | "image/jpeg";
const FILE_TYPES: readonly FileType[] = ["text/plain", "application/json", "image/png", "image/jpeg"];

const CONSENTS: readonly string[] = ["pending", "granted", "refused"];

/** `at fn (location)` or `at location`, from V8 and Hermes. */
const AT = /^\s+at (?:(.*?) \((.*)\)|(.*))$/;
/** `fn@file:line:col` or `fn@[native code]`, from JavaScriptCore. */
const JSC = /^(.*?)@(\[native code\]|.*:\d+:\d+)$/;
const LOCATION = /^(.*?)(?::(\d+))?(?::(\d+))?$/;
const NATIVE = new Set(["native", "[native code]", "<anonymous>"]);

/** `s` cut to at most 512 UTF-8 bytes, on a code point boundary. */
function cut(s: string): string {
  let bytes = 0;
  let i = 0;
  for (const ch of s) {
    const cp = ch.codePointAt(0)!;
    bytes += cp < 0x80 ? 1 : cp < 0x800 ? 2 : cp < 0x10000 ? 3 : 4;
    if (bytes > 512) return s.slice(0, i);
    i += ch.length;
  }
  return s;
}

function frame(fn: string | undefined, location: string): FrameMessage | null {
  const f: FrameMessage = { inApp: false };
  if (fn && fn !== "anonymous" && fn !== "<anonymous>") f.function = cut(fn);
  if (!NATIVE.has(location)) {
    const [, file, line, column] = LOCATION.exec(location.replace(/^address at /, ""))!;
    if (file) {
      f.file = cut(file);
      f.inApp = !file.includes("node_modules");
    }
    if (line) f.line = Number(line);
    if (column) f.column = Number(column);
  }
  return f.function || f.file ? f : null;
}

/**
 * Protocol frames from a V8, Hermes or JavaScriptCore `error.stack`, failing frame first, at most 50.
 *
 * A Hermes release bundle gives line 1 and the bytecode offset as the column, as monitor-v1 expects. Lines that
 * aren't frames, such as the message, are skipped.
 */
export function parseStack(stack: string | undefined): FrameMessage[] {
  const list: FrameMessage[] = [];
  for (const line of (stack ?? "").split("\n")) {
    if (list.length === 50) break;
    const at = AT.exec(line);
    const jsc = at ? null : JSC.exec(line.trim());
    const f = at ? frame(at[1], at[2] ?? at[3]) : jsc ? frame(jsc[1], jsc[2]) : null;
    if (f) list.push(f);
  }
  return list;
}

/** An Error and its `cause` chain, at most 8, in protocol form. Any other value becomes one "Error". */
function exceptions(error: unknown): ExceptionMessage[] {
  const list: ExceptionMessage[] = [];
  let e = error;
  do {
    list.push(e instanceof Error
      ? { type: e.name, message: e.message, language: "javascript", frames: parseStack(e.stack) }
      : { type: "Error", message: String(e), language: "javascript", frames: [] });
    e = e instanceof Error ? e.cause : undefined;
  } while (e != null && list.length < 8);
  return list;
}

/** The JavaScript API over one native module, in one JavaScript runtime. */
/** A URL's host (no user, password or port) and path, without its query or fragment; a relative URL has no host. */
export function urlParts(url: string): { host: string | null; path: string } {
  const m = /^(?:[a-z][a-z0-9+.-]*:)?\/\/(?:[^@/?#]*@)?(\[[^\]]*\]|[^:/?#]*)(?::\d*)?([^?#]*)/i.exec(url);
  const path = (m ? m[2] : url.split(/[?#]/)[0]) || "/";
  return { host: m && m[1] ? m[1].toLowerCase() : null, path: path.startsWith("/") ? path : `/${path}` };
}

export function createMonitor(native: Spec, runtime: Runtime = globalThis as Runtime, reactNativeVersion = "") {
  const log = (severity: string) => (body: string, attributes: Attributes = {}) => native.log(severity, body, attributes);
  const recordHttp = (method: string, url: string, call: { status?: number; startMs: number; durationMs: number; failure?: string }) => {
    const { host, path } = urlParts(url);
    native.recordHttp(method, host, path, call.status ?? -1, call.startMs, call.durationMs, call.failure ?? null);
  };
  const capture = (error: unknown, handled: boolean, mechanism: string, fatal: boolean) =>
    native.captureException(exceptions(error), handled, mechanism, error instanceof Error ? error.stack ?? null : null, fatal);
  /** An uncaught error must never stop the app's own handling, so a failed capture is dropped. */
  const report = (error: unknown, mechanism: string, fatal: boolean) => {
    try {
      capture(error, false, mechanism, fatal);
    } catch {}
  };
  let installed = false;

  /** Uncaught errors and, in a Hermes release build, unhandled rejections. Dev builds leave the rejection tracker to LogBox. */
  function install() {
    const errorUtils = runtime.ErrorUtils;
    if (errorUtils) {
      const previous = errorUtils.getGlobalHandler();
      errorUtils.setGlobalHandler((...args: Parameters<Handler>) => {
        report(args[0], "jsGlobal", args[1] === true);
        previous?.(...args);
      });
    }
    if (!runtime.__DEV__) {
      runtime.HermesInternal?.enablePromiseRejectionTracker?.({
        allRejections: true,
        onUnhandled: (_id, rejection) => report(rejection, "jsPromise", false),
        onHandled: () => {},
      });
    }
  }

  return {
    /**
     * Starts monitoring once, at the top of index.js. False when the embedded file is missing or invalid, or in a debug build without `sendDebug`.
     *
     * After a successful start it installs the uncaught error handlers once; each one calls the handler installed before it.
     */
    async start(options: StartOptions = {}): Promise<boolean> {
      const active = await native.start(
        options.sendDebug ?? false,
        VERSION,
        options.accessibilityContext ?? false,
        INTEGRATIONS,
        runtimeContext(runtime, reactNativeVersion),
      );
      if (active && !installed) {
        installed = true;
        install();
      }
      return active;
    },

    setConsent(consent: Consent) {
      if (!CONSENTS.includes(consent)) throw new TypeError(`consent must be pending, granted or refused, not ${String(consent)}`);
      native.setConsent(consent);
    },

    log: { debug: log("debug"), info: log("info"), warning: log("warning"), error: log("error") },

    addStep: (body: string) => native.addStep(body),
    addScreen: (name: string) => native.addScreen(name),

    /** Sends `message` at `level` as an issue grouped by its text. */
    captureMessage(message: string, level: Level = "info") {
      if (!LEVELS.includes(level)) throw new TypeError(`level must be ${LEVELS.join(", ")}, not ${String(level)}`);
      native.captureMessage(message, level);
    },

    /** Sets extra data sent with each error: a string, number or boolean; null removes `key`. At most 20 keys. */
    setExtra(key: string, value: string | number | boolean | null) {
      if (value !== null && !["string", "number", "boolean"].includes(typeof value)) throw new TypeError("extra values are strings, numbers or booleans");
      native.setExtra(key, value);
    },

    /**
     * Sends what the user wrote, and the name and email they chose to give. Pass `errorId` (`lastErrorId()` in a crash
     * dialog) when it is about an error.
     */
    captureFeedback(message: string, contact: { name?: string; email?: string; errorId?: string } = {}) {
      if (typeof message !== "string" || message.trim() === "") throw new TypeError("feedback needs a message");
      native.captureFeedback(message, contact.name ?? null, contact.email ?? null, contact.errorId ?? null);
    },

    /** The last error's ID, kept across a crash, for feedback about it; null with none. */
    lastErrorId: (): string | null => native.lastErrorId(),

    /** Adds `value` (1 by default) to the counter `name`, like `cart.items_added`. */
    increment(name: string, value = 1, tags: Record<string, string> = {}) {
      native.metric("counter", name, value, null, tags);
    },

    /** Records one measured `value` of `name`, like a duration in `ms`; Explore shows its percentiles. */
    distribution(name: string, value: number, unit?: MetricUnit, tags: Record<string, string> = {}) {
      if (unit !== undefined && !METRIC_UNITS.includes(unit)) throw new TypeError(`unit must be ${METRIC_UNITS.join(", ")}, not ${String(unit)}`);
      native.metric("distribution", name, value, unit ?? null, tags);
    },

    /** Records the current level of `name`, like a cache size in `mb`; Explore shows its last value. */
    gauge(name: string, value: number, unit?: MetricUnit, tags: Record<string, string> = {}) {
      if (unit !== undefined && !METRIC_UNITS.includes(unit)) throw new TypeError(`unit must be ${METRIC_UNITS.join(", ")}, not ${String(unit)}`);
      native.metric("gauge", name, value, unit ?? null, tags);
    },

    /**
     * Attaches a file to the next error: `text/plain`, `application/json`, `image/png` or `image/jpeg`, its bytes as `base64`,
     * at most 256 KiB, at most 3 files. Returns false when it was not kept. Reading it in the console needs the sensitive-data permission.
     */
    addAttachment(name: string, base64: string, contentType: FileType): boolean {
      if (!FILE_TYPES.includes(contentType)) throw new TypeError(`contentType must be ${FILE_TYPES.join(", ")}, not ${String(contentType)}`);
      return native.addAttachment(name, base64, contentType);
    },

    /** A tap on `target`, a label and never typed text: a `tap` step when the taps option is on, and a `ui.action` span in the current trace. */
    addTap: (target: string | null) => native.addTap(target),

    /** A finished HTTP call, as an `http.client` span in the current trace when tracing samples it (ADR-0045). The URL's query and fragment are never sent. */
    recordHttp,

    /** `fetch` that records each call with {@link recordHttp}; the app's own `fetch` is left as it is. */
    fetch: async (input: string | { url: string }, init?: { method?: string; signal?: unknown }) => {
      const fetcher = runtime.fetch;
      if (!fetcher) throw new TypeError("fetch is not available");
      const url = typeof input === "string" ? input : input.url;
      const method = init?.method ?? (typeof input === "string" ? undefined : (input as { method?: string }).method) ?? "GET";
      const startMs = Date.now();
      try {
        const res = await fetcher(input, init);
        recordHttp(method, url, { status: res.status, startMs, durationMs: Date.now() - startMs });
        return res;
      } catch (e) {
        const failure = (e as { name?: string })?.name === "AbortError" ? "cancelled" : "error";
        recordHttp(method, url, { startMs, durationMs: Date.now() - startMs, failure });
        throw e;
      }
    },

    /** A handled error with its causes and their parsed frames. The stack also goes along as text; the core cuts it to 32 KiB. */
    captureError(error: unknown) {
      capture(error, true, "captured", false);
    },

    /** Errors carry this ID (stored hashed by the server) until it is set to null. */
    setUser: (id: string | null) => native.setUser(id),

    /** A handled `PatchPilotTestError`, sent at once, for the console's setup checklist. */
    sendTestError: () => native.sendTestError(),

    flush: () => native.flush(),
    deleteData: () => native.deleteData(),

    /**
     * Allows a masked screenshot with each error from now on, within what the build, the console and consent allow.
     * Off at start. Show the user that the screen may be captured.
     */
    startCapture: () => native.setCapture(true),
    stopCapture: () => native.setCapture(false),
  };
}
