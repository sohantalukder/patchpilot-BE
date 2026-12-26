import assert from "node:assert/strict";
import { test } from "node:test";

import { createClient } from "../src/client.ts";
import type { ChangeEvent, FlagMessage, Spec } from "../src/NativePatchPilotData.ts";

function fakeNative(values: Record<string, unknown>, flags: Record<string, FlagMessage> = {}) {
  const listeners = new Set<(e: ChangeEvent) => void>();
  const calls: unknown[][] = [];
  const pick = (key: string, type: string) => {
    const v = values[key];
    return Promise.resolve(typeof v === type ? v : null);
  };
  const native = {
    getBool: (k: string) => pick(k, "boolean"),
    getInt: (k: string) => pick(k, "number"),
    getDouble: (k: string) => pick(k, "number"),
    getString: (k: string) => pick(k, "string"),
    getJson: (k: string) => pick(`json:${k}`, "string"),
    flag: (k: string, attrs: Record<string, string>) => {
      calls.push(["flag", k, attrs]);
      return Promise.resolve(flags[k] ?? null);
    },
    resource: (p: string) => Promise.resolve(p === "img/logo.png" ? "/data/rev1/img/logo.png" : null),
    revisionId: () => Promise.resolve("rev1"),
    refresh: () => Promise.resolve({ status: "error", revisionId: "rev1", error: "network" }),
    onChange: (fn: (e: ChangeEvent) => void) => {
      listeners.add(fn);
      return { remove: () => listeners.delete(fn) };
    },
  } as unknown as Spec;
  return { native, listeners, calls };
}

test("typed getters pass the native answer through", async () => {
  const c = createClient(fakeNative({ on: true, n: 20, title: "Welcome" }).native);
  assert.equal(await c.getBool("on"), true);
  assert.equal(await c.getInt("n"), 20);
  assert.equal(await c.getString("title"), "Welcome");
  assert.equal(await c.getString("missing"), null);
  assert.equal(await c.getBool("title"), null);
});

test("getJson decodes the signed text and keeps null", async () => {
  const c = createClient(fakeNative({ "json:theme": '{"dark":false,"n":[1,2]}' }).native);
  assert.deepEqual(await c.getJson("theme"), { dark: false, n: [1, 2] });
  assert.equal(await c.getJson("missing"), null);
});

test("flag decodes json variants and passes attributes to the device evaluator", async () => {
  const f = fakeNative({}, {
    banner: { variant: "on", type: "bool", value: true },
    layout: { variant: "b", type: "json", value: '{"cols":3}' },
  });
  const c = createClient(f.native);
  assert.deepEqual(await c.flag("banner"), { variant: "on", value: true });
  assert.deepEqual(await c.flag("layout", { tier: "gold" }), { variant: "b", value: { cols: 3 } });
  assert.equal(await c.flag("missing"), null);
  assert.deepEqual(f.calls, [["flag", "banner", {}], ["flag", "layout", { tier: "gold" }], ["flag", "missing", {}]]);
});

test("resource, revisionId and refresh", async () => {
  const c = createClient(fakeNative({}).native);
  assert.equal(await c.resource("img/logo.png"), "/data/rev1/img/logo.png");
  assert.equal(await c.resource("nope"), null);
  assert.equal(await c.revisionId(), "rev1");
  assert.deepEqual(await c.refresh(), { status: "error", revisionId: "rev1", error: "network" });
});

test("change listeners get the revision ID and can be removed", () => {
  const f = fakeNative({});
  const c = createClient(f.native);
  const seen: (string | null)[] = [];
  const sub = c.addChangeListener((id) => seen.push(id));
  for (const fn of f.listeners) fn({ revisionId: "rev2" });
  for (const fn of f.listeners) fn({ revisionId: null });
  sub.remove();
  assert.equal(f.listeners.size, 0);
  assert.deepEqual(seen, ["rev2", null]);
});
