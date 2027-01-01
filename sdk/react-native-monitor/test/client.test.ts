import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { createMonitor, INTEGRATIONS, parseStack, type Runtime, runtimeContext, urlParts, VERSION } from "../src/client.ts";
import type { Spec } from "../src/NativePatchPilotMonitor.ts";

function fakeNative() {
  const calls: unknown[][] = [];
  const record = (name: string) => (...args: unknown[]) => {
    calls.push([name, ...args]);
  };
  const starts: unknown[][] = [];
  const native = {
    start: (sendDebug: boolean, version: string, ...extras: unknown[]) => {
      calls.push(["start", sendDebug, version]);
      starts.push(extras);
      return Promise.resolve(true);
    },
    setConsent: record("setConsent"),
    log: record("log"),
    addStep: record("addStep"),
    addScreen: record("addScreen"),
    addTap: record("addTap"),
    captureMessage: record("captureMessage"),
    setExtra: record("setExtra"),
    metric: record("metric"),
    captureFeedback: record("captureFeedback"),
    lastErrorId: () => "e1",
    addAttachment: (...args: unknown[]) => {
      calls.push(["addAttachment", ...args]);
      return true;
    },
    recordHttp: record("recordHttp"),
    captureException: (...args: unknown[]) => {
      calls.push(["captureException", ...args]);
      return true;
    },
    setUser: record("setUser"),
    sendTestError: record("sendTestError"),
    flush: record("flush"),
    deleteData: record("deleteData"),
    setCapture: record("setCapture"),
  } as unknown as Spec;
  return { native, calls, starts };
}

test("start passes sendDebug and the package version", async () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  assert.equal(await m.start(), true);
  await m.start({ sendDebug: true });
  assert.deepEqual(f.calls, [["start", false, VERSION], ["start", true, VERSION]]);
  assert.equal(VERSION, JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8")).version);
});

test("start passes accessibilityContext, the integrations and the runtime context", async () => {
  const f = fakeNative();
  const hermes = { HermesInternal: { getRuntimeProperties: () => ({ "OSS Release Version": "0.79.2" }) }, __DEV__: false } as Runtime;
  await createMonitor(f.native, hermes, "0.79.2").start({ accessibilityContext: true });
  assert.deepEqual(f.starts[0], [true, INTEGRATIONS, { name: "react-native", version: "0.79.2", engine: "hermes", engineVersion: "0.79.2", mode: "release" }]);
  await createMonitor(f.native, {}).start();
  assert.deepEqual(f.starts[1], [false, INTEGRATIONS, { name: "react-native", mode: "release", engine: "jsc" }]);
  assert.deepEqual(runtimeContext({ __DEV__: true }, ""), { name: "react-native", mode: "debug", engine: "jsc" });
});

test("log severities and attributes", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.log.debug("d");
  m.log.info("i", { n: 1 });
  m.log.warning("Cart was empty", { cartId: "c-1", paid: false });
  m.log.error("e");
  assert.deepEqual(f.calls, [
    ["log", "debug", "d", {}],
    ["log", "info", "i", { n: 1 }],
    ["log", "warning", "Cart was empty", { cartId: "c-1", paid: false }],
    ["log", "error", "e", {}],
  ]);
});

test("setConsent accepts the three states and refuses anything else", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.setConsent("granted");
  m.setConsent("refused");
  m.setConsent("pending");
  assert.throws(() => m.setConsent("yes" as never), TypeError);
  assert.deepEqual(f.calls, [["setConsent", "granted"], ["setConsent", "refused"], ["setConsent", "pending"]]);
});

test("captureError maps an Error and its causes, each with its frames, and the first stack", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  const root = new RangeError("socket closed");
  const cause = new Error("payment declined", { cause: root });
  const err = new TypeError("checkout failed", { cause });
  m.captureError(err);
  assert.deepEqual(f.calls, [["captureException", [
    { type: "TypeError", message: "checkout failed", language: "javascript", frames: parseStack(err.stack) },
    { type: "Error", message: "payment declined", language: "javascript", frames: parseStack(cause.stack) },
    { type: "RangeError", message: "socket closed", language: "javascript", frames: parseStack(root.stack) },
  ], true, "captured", err.stack, false]]);
  const top = parseStack(err.stack)[0];
  assert.ok(top.file?.endsWith("client.test.ts") && top.inApp && top.line! > 0, JSON.stringify(top));
});

test("captureError keeps a non-Error cause and stops at 8", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.captureError(new Error("outer", { cause: "timeout" }));
  const loop = new Error("loop");
  loop.cause = loop;
  m.captureError(loop);
  const [first, second] = f.calls as [string, { type: string; message: string }[]][];
  assert.deepEqual(first[1].map((e) => [e.type, e.message]), [["Error", "outer"], ["Error", "timeout"]]);
  assert.equal(second[1].length, 8);
});

test("captureError turns a non-Error value into one Error without a trace", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.captureError("boom");
  m.captureError({ code: 3 });
  assert.deepEqual(f.calls, [
    ["captureException", [{ type: "Error", message: "boom", language: "javascript", frames: [] }], true, "captured", null, false],
    ["captureException", [{ type: "Error", message: "[object Object]", language: "javascript", frames: [] }], true, "captured", null, false],
  ]);
});

test("the other calls pass straight through", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.addStep("Tapped Pay");
  m.addScreen("Checkout");
  m.setUser("u-4821");
  m.setUser(null);
  m.sendTestError();
  m.flush();
  m.deleteData();
  m.startCapture();
  m.stopCapture();
  assert.deepEqual(f.calls, [
    ["addStep", "Tapped Pay"], ["addScreen", "Checkout"], ["setUser", "u-4821"], ["setUser", null], ["sendTestError"], ["flush"], ["deleteData"], ["setCapture", true], ["setCapture", false],
  ]);
});

test("messages and extra data are checked, then passed through", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.captureMessage("Cache cleared");
  m.captureMessage("Low disk", "warning");
  m.setExtra("cart", 4);
  m.setExtra("cart", null);
  assert.throws(() => m.captureMessage("x", "verbose" as never), /level must be/);
  assert.throws(() => m.setExtra("x", { a: 1 } as never), /strings, numbers or booleans/);
  assert.deepEqual(f.calls, [["captureMessage", "Cache cleared", "info"], ["captureMessage", "Low disk", "warning"], ["setExtra", "cart", 4], ["setExtra", "cart", null]]);
});

test("parseStack reads Hermes release and dev frames", () => {
  assert.deepEqual(parseStack([
    "TypeError: undefined is not a function",
    "    at pay (address at index.android.bundle:1:123456)",
    "    at anonymous (address at index.android.bundle:1:99)",
    "    at map (native)",
    "    at anonymous (native)",
    "    at render (address at /app/node_modules/react-native/index.bundle:1:42)",
    "    at tap (http://localhost:8081/index.bundle?platform=ios&dev=true:1201:15)",
    "this line is not a frame",
  ].join("\n")), [
    { function: "pay", file: "index.android.bundle", line: 1, column: 123456, inApp: true },
    { file: "index.android.bundle", line: 1, column: 99, inApp: true },
    { function: "map", inApp: false },
    { function: "render", file: "/app/node_modules/react-native/index.bundle", line: 1, column: 42, inApp: false },
    { function: "tap", file: "http://localhost:8081/index.bundle?platform=ios&dev=true", line: 1201, column: 15, inApp: true },
  ]);
});

test("parseStack reads V8 and JavaScriptCore frames", () => {
  assert.deepEqual(parseStack([
    "Error: mail a@b.com failed",
    "    at Checkout.pay (/app/src/checkout.ts:12:7)",
    "    at /app/node_modules/lib/index.js:3:1",
    "    at Array.map (<anonymous>)",
    "pay@/app/src/checkout.js:12:7",
    "@/app/node_modules/lib/index.js:3:1",
    "forEach@[native code]",
    "[native code]",
  ].join("\n")), [
    { function: "Checkout.pay", file: "/app/src/checkout.ts", line: 12, column: 7, inApp: true },
    { file: "/app/node_modules/lib/index.js", line: 3, column: 1, inApp: false },
    { function: "Array.map", inApp: false },
    { function: "pay", file: "/app/src/checkout.js", line: 12, column: 7, inApp: true },
    { file: "/app/node_modules/lib/index.js", line: 3, column: 1, inApp: false },
    { function: "forEach", inApp: false },
  ]);
  assert.deepEqual(parseStack(undefined), []);
});

test("parseStack keeps 50 frames and cuts names to 512 bytes", () => {
  const stack = Array.from({ length: 60 }, (_, i) => `    at f${i} (/app/a.js:${i + 1}:1)`).join("\n");
  const frames = parseStack(stack);
  assert.equal(frames.length, 50);
  assert.equal(frames[0].function, "f0");
  assert.equal(frames[49].function, "f49");
  const [long] = parseStack(`    at ${"é".repeat(300)} (/app/a.js:1:1)`);
  assert.equal(long.function, "é".repeat(256));
});

function fakeRuntime(dev = false) {
  const seen: unknown[][] = [];
  let tracker: { onUnhandled: (id: number, rejection: unknown) => void } | undefined;
  let handler: (error: unknown, isFatal?: boolean) => void = (...args) => {
    seen.push(args);
  };
  const runtime: Runtime = {
    ErrorUtils: { getGlobalHandler: () => handler, setGlobalHandler: (h) => { handler = h; } },
    HermesInternal: { enablePromiseRejectionTracker: (o) => { tracker = o; } },
    __DEV__: dev,
  };
  return { runtime, seen, handler: () => handler, tracker: () => tracker };
}

test("start installs the global handler once, after a successful start", async () => {
  const f = fakeNative();
  const r = fakeRuntime();
  const original = r.handler();
  const m = createMonitor(f.native, r.runtime);
  await m.start();
  const installed = r.handler();
  assert.notEqual(installed, original);
  await m.start();
  assert.equal(r.handler(), installed);

  const off = fakeRuntime();
  const offOriginal = off.handler();
  const failed = { ...fakeNative().native, start: () => Promise.resolve(false) } as Spec;
  await createMonitor(failed, off.runtime).start();
  assert.equal(off.handler(), offOriginal);
  assert.equal(off.tracker(), undefined);
});

test("the global handler captures each error once, then calls the previous one with the same arguments", async () => {
  const f = fakeNative();
  const r = fakeRuntime();
  await createMonitor(f.native, r.runtime).start();
  const order: string[] = [];
  const capture = f.native.captureException;
  f.native.captureException = (...args) => {
    order.push("capture");
    return capture(...args);
  };
  const fatal = new Error("render failed");
  const soft = new Error("soft");
  r.handler()(fatal, true);
  order.push(`previous ${r.seen.length}`);
  r.handler()(soft, false);
  r.handler()("thrown string");
  assert.deepEqual(order, ["capture", "previous 1", "capture", "capture"]);
  assert.deepEqual(r.seen, [[fatal, true], [soft, false], ["thrown string"]]);
  const captures = f.calls.filter((c) => c[0] === "captureException");
  assert.deepEqual(captures.map((c) => [(c[1] as { message: string }[])[0].message, c[2], c[3], c[4], c[5]]), [
    ["render failed", false, "jsGlobal", fatal.stack, true],
    ["soft", false, "jsGlobal", soft.stack, false],
    ["thrown string", false, "jsGlobal", null, false],
  ]);
});

test("a failed capture still calls the previous handler", async () => {
  const f = fakeNative();
  const r = fakeRuntime();
  await createMonitor(f.native, r.runtime).start();
  f.native.captureException = () => {
    throw new Error("native gone");
  };
  const err = new Error("x");
  r.handler()(err, true);
  assert.deepEqual(r.seen, [[err, true]]);
});

test("unhandled rejections are jsPromise, not fatal, in a release build only", async () => {
  const f = fakeNative();
  const r = fakeRuntime();
  await createMonitor(f.native, r.runtime).start();
  const err = new TypeError("no total");
  r.tracker()!.onUnhandled(1, err);
  r.tracker()!.onUnhandled(2, 404);
  assert.deepEqual(f.calls.slice(1), [
    ["captureException", [{ type: "TypeError", message: "no total", language: "javascript", frames: parseStack(err.stack) }], false, "jsPromise", err.stack, false],
    ["captureException", [{ type: "Error", message: "404", language: "javascript", frames: [] }], false, "jsPromise", null, false],
  ]);

  const dev = fakeRuntime(true);
  const devOriginal = dev.handler();
  await createMonitor(fakeNative().native, dev.runtime).start();
  assert.equal(dev.tracker(), undefined);
  assert.notEqual(dev.handler(), devOriginal);
});

test("urlParts keeps the host and path, never the query, fragment, user or port", () => {
  assert.deepEqual(urlParts("https://me:pw@API.example.com:8443/v1/cart?id=4#top"), { host: "api.example.com", path: "/v1/cart" });
  assert.deepEqual(urlParts("https://example.com"), { host: "example.com", path: "/" });
  assert.deepEqual(urlParts("/v1/checkout?t=1"), { host: null, path: "/v1/checkout" });
  assert.deepEqual(urlParts("v1/items"), { host: null, path: "/v1/items" });
  assert.deepEqual(urlParts("http://[::1]:3000/x"), { host: "[::1]", path: "/x" });
});

test("taps, recorded calls and the fetch wrapper reach the core for tracing", async () => {
  const { native, calls } = fakeNative();
  let fail = false;
  const runtime = {
    fetch: async (input: string | { url: string }) => {
      if (fail) throw Object.assign(new Error("aborted"), { name: "AbortError" });
      return { status: typeof input === "string" && input.endsWith("missing") ? 404 : 200 };
    },
  } as Runtime;
  const m = createMonitor(native as unknown as Spec, runtime);
  m.addTap("Pay");
  m.recordHttp("POST", "https://api.example.com/v1/checkout?token=1", { startMs: 1000, durationMs: 30000, failure: "timeout" });
  const res = await m.fetch("https://api.example.com/missing", { method: "GET" });
  assert.equal(res.status, 404);
  fail = true;
  await assert.rejects(m.fetch({ url: "https://api.example.com/v1/cart" }, { method: "POST" }));
  const http = calls.filter((c) => c[0] === "recordHttp");
  assert.deepEqual(calls[0], ["addTap", "Pay"]);
  assert.deepEqual(http[0], ["recordHttp", "POST", "api.example.com", "/v1/checkout", -1, 1000, 30000, "timeout"]);
  assert.deepEqual(http[1].slice(0, 5), ["recordHttp", "GET", "api.example.com", "/missing", 404]);
  assert.equal(http[1][7], null);
  assert.deepEqual([http[2][1], http[2][3], http[2][4], http[2][7]], ["POST", "/v1/cart", -1, "cancelled"]);
  await assert.rejects(createMonitor(native as unknown as Spec, {} as Runtime).fetch("/x"), TypeError);
});

test("files are checked for their type, then passed through", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  assert.equal(m.addAttachment("sync.log", "ZmFpbGVk", "text/plain"), true);
  assert.throws(() => m.addAttachment("a.zip", "UEs=", "application/zip" as never), /contentType must be/);
  assert.deepEqual(f.calls.filter((c) => c[0] === "addAttachment"), [["addAttachment", "sync.log", "ZmFpbGVk", "text/plain"]]);
});

test("metrics pass their type and unit, and a bad unit throws", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.increment("cart.items_added");
  m.distribution("checkout.total_ms", 1840.5, "ms", { plan: "pro" });
  m.gauge("cache.size", 12);
  assert.throws(() => m.gauge("cache.size", 12, "hours" as never), /unit must be/);
  assert.deepEqual(f.calls.filter((c) => c[0] === "metric"), [
    ["metric", "counter", "cart.items_added", 1, null, {}],
    ["metric", "distribution", "checkout.total_ms", 1840.5, "ms", { plan: "pro" }],
    ["metric", "gauge", "cache.size", 12, null, {}],
  ]);
});

test("feedback passes its contact and the last error, and needs a message", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  m.captureFeedback("Pay did nothing", { email: "dana@example.com", errorId: m.lastErrorId() ?? undefined });
  m.captureFeedback("Slow search");
  assert.throws(() => m.captureFeedback("  "), /needs a message/);
  assert.deepEqual(f.calls.filter((c) => c[0] === "captureFeedback"), [
    ["captureFeedback", "Pay did nothing", null, "dana@example.com", "e1"],
    ["captureFeedback", "Slow search", null, null, null],
  ]);
});
