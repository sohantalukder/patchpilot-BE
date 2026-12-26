import Native from "./NativePatchPilotData";
import { createClient } from "./client";

export type { FlagContext, FlagValue, RefreshResult, Subscription } from "./client";

const client = createClient(Native);

export const { getBool, getInt, getDouble, getString, getJson, flag, resource, revisionId, refresh, addChangeListener } = client;
