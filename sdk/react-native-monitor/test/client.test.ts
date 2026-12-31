import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { createMonitor, VERSION } from "../src/client.ts";
import type { Spec } from "../src/NativePatchPilotMonitor.ts";

function fakeNative() {
  const calls: unknown[][] = [];
  const record = (name: string) => (...args: unknown[]) => {
    calls.push([name, ...args]);
  };
  const native = {
    start: (sendDebug: boolean, version: string) => {
      calls.push(["start", sendDebug, version]);
      return Promise.resolve(true);
    },
    setConsent: record("setConsent"),
    log: record("log"),
    addStep: record("addStep"),
    addScreen: record("addScreen"),
    captureException: record("captureException"),
    setUser: record("setUser"),
    sendTestError: record("sendTestError"),
    flush: record("flush"),
  } as unknown as Spec;
  return { native, calls };
}

test("start passes sendDebug and the package version", async () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  assert.equal(await m.start(), true);
  await m.start({ sendDebug: true });
  assert.deepEqual(f.calls, [["start", false, VERSION], ["start", true, VERSION]]);
  assert.equal(VERSION, JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8")).version);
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

test("captureError maps an Error and its causes, with the first stack", () => {
  const f = fakeNative();
  const m = createMonitor(f.native);
  const root = new RangeError("socket closed");
  const err = new TypeError("checkout failed", { cause: new Error("payment declined", { cause: root }) });
  m.captureError(err);
  assert.deepEqual(f.calls, [["captureException", [
    { type: "TypeError", message: "checkout failed", language: "javascript" },
    { type: "Error", message: "payment declined", language: "javascript" },
    { type: "RangeError", message: "socket closed", language: "javascript" },
  ], true, "captured", err.stack]]);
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
    ["captureException", [{ type: "Error", message: "boom", language: "javascript" }], true, "captured", null],
    ["captureException", [{ type: "Error", message: "[object Object]", language: "javascript" }], true, "captured", null],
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
  assert.deepEqual(f.calls, [
    ["addStep", "Tapped Pay"], ["addScreen", "Checkout"], ["setUser", "u-4821"], ["setUser", null], ["sendTestError"], ["flush"],
  ]);
});
