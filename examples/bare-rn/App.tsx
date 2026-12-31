import { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  Image,
  NativeModules,
  Platform,
  Pressable,
  ScrollView,
  StatusBar,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  useColorScheme,
  View,
} from 'react-native';
import { SafeAreaProvider, useSafeAreaInsets } from 'react-native-safe-area-context';
import {
  checkForUpdate,
  checkStoreUpdate,
  getStatus,
  markHealthy,
  openStore,
  startStoreUpdate,
  type CheckResult,
  type Status,
} from '@sohantalukder/patchpilot-react-native';
import * as PatchPilotData from '@sohantalukder/patchpilot-react-native-data';
import { Monitor } from '@sohantalukder/patchpilot-react-native-monitor';

import { BUNDLE_LABEL, SHOW_BADGE } from './release';

const light = {
  bg: '#fafafa',
  card: '#ffffff',
  text: '#18181b',
  muted: '#71717a',
  rule: '#e4e4e7',
  brand: '#f2541b',
  brandText: '#c2410c',
  ok: '#15803d',
  bad: '#b91c1c',
  buttonText: '#ffffff',
};
const dark: typeof light = {
  bg: '#09090b',
  card: '#18181b',
  text: '#fafafa',
  muted: '#a1a1aa',
  rule: '#27272a',
  brand: '#ff6a2b',
  brandText: '#ff9a66',
  ok: '#4ade80',
  bad: '#f87171',
  buttonText: '#ffffff',
};

export default function App() {
  const scheme = useColorScheme();
  return (
    <SafeAreaProvider>
      <StatusBar barStyle={scheme === 'dark' ? 'light-content' : 'dark-content'} />
      <Home palette={scheme === 'dark' ? dark : light} />
    </SafeAreaProvider>
  );
}

function Home({ palette: c }: { palette: typeof light }) {
  const insets = useSafeAreaInsets();
  const [status, setStatus] = useState<Status | null>(null);
  const [result, setResult] = useState<CheckResult | null>(null);
  const [checking, setChecking] = useState(false);

  const refresh = useCallback(() => getStatus().then(setStatus), []);

  useEffect(() => {
    // The first screen rendered: tell the SDK this bundle works, then look for an update in the background.
    markHealthy();
    refresh();
    checkForUpdate().then(r => {
      setResult(r);
      refresh();
    });
  }, [refresh]);

  const check = async () => {
    setChecking(true);
    setResult(await checkForUpdate());
    await refresh();
    setChecking(false);
  };

  const onUpdate = status && status.running !== 'embedded';
  return (
    <ScrollView
      style={{ backgroundColor: c.bg }}
      contentContainerStyle={[styles.page, { paddingTop: insets.top + 24, paddingBottom: insets.bottom + 32 }]}
    >
      <View style={styles.brandRow}>
        <View style={[styles.mark, { backgroundColor: c.brand }]}>
          <Text style={styles.markGlyph}>⌃</Text>
        </View>
        <Text style={[styles.brandName, { color: c.text }]}>PatchPilot Sample</Text>
      </View>

      <StoreBanner c={c} />
      <DataCard c={c} />
      <MonitorCard c={c} />

      <View style={[styles.card, { backgroundColor: c.card, borderColor: c.rule }]}>
        {SHOW_BADGE ? (
          <Image source={require('./assets/badge.png')} style={styles.badge} accessibilityIgnoresInvertColors accessible={false} />
        ) : null}
        <Text style={[styles.eyebrow, { color: c.muted }]}>Running</Text>
        <Text style={[styles.label, { color: c.text }]} accessibilityRole="header">
          {BUNDLE_LABEL}
        </Text>
        <View style={styles.sourceRow}>
          <View style={[styles.dot, { backgroundColor: onUpdate ? c.brand : c.muted }]} />
          <Text style={[styles.source, { color: onUpdate ? c.brandText : c.muted }]}>
            {status == null ? 'Reading status…' : onUpdate ? `Update ${short(status.running)}` : 'Embedded bundle'}
          </Text>
        </View>
      </View>

      <View style={[styles.card, styles.list, { backgroundColor: c.card, borderColor: c.rule }]}>
        <Row c={c} name="Channel" value={status?.channel ?? '—'} />
        <Row c={c} name="Generation" value={status ? String(status.generation) : '—'} />
        <Row c={c} name="Waiting for restart" value={status?.pendingUpdateId ? short(status.pendingUpdateId) : 'Nothing'} />
        <Row c={c} name="Last check" value={status?.lastCheck ? new Date(status.lastCheck * 1000).toLocaleTimeString() : 'Never'} />
        <Row c={c} name="Set aside" value={status && status.quarantined.length > 0 ? String(status.quarantined.length) : 'None'} last />
      </View>

      <Pressable
        onPress={check}
        disabled={checking}
        accessibilityRole="button"
        accessibilityState={{ disabled: checking, busy: checking }}
        style={({ pressed }) => [styles.button, { backgroundColor: c.text, opacity: pressed || checking ? 0.7 : 1 }]}
      >
        {checking ? <ActivityIndicator color={c.bg} /> : null}
        <Text style={[styles.buttonText, { color: c.bg }]}>{checking ? 'Checking…' : 'Check for update'}</Text>
      </Pressable>

      {result ? <Outcome c={c} result={result} pending={status?.pendingUpdateId ?? null} running={status?.running ?? null} /> : null}
      {status?.lastError ? <Text style={[styles.note, { color: c.bad }]}>Last problem: {status.lastError}</Text> : null}
      <Text style={[styles.note, { color: c.muted }]}>
        Updates download in the background and start the next time the app opens from scratch.
      </Text>
    </ScrollView>
  );
}

// The demo's numeric App Store ID; any number will do on the simulator, which can't load store pages.
const APP_STORE_ID = '1234567890';

/** "Update available" from checkStoreUpdate(). On Android, Play only offers updates to apps installed from Play. */
function StoreBanner({ c }: { c: typeof light }) {
  const [latest, setLatest] = useState<string | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  useEffect(() => {
    checkStoreUpdate().then(u => setLatest(u?.latestVersion ?? null), (e: Error) => setFailure(e.message));
  }, []);
  const open = async () => {
    if (!(await startStoreUpdate('flexible'))) await openStore(APP_STORE_ID);
  };
  if (latest == null && failure == null) return null;
  return (
    <View style={[styles.card, styles.banner, { backgroundColor: c.card, borderColor: c.brand }]} accessibilityLiveRegion="polite">
      <Text style={[styles.bannerTitle, { color: c.text }]}>
        {latest ? `Update available: version ${latest}` : 'Store check: no update offered here'}
      </Text>
      <Text style={[styles.note, styles.left, { color: c.muted }]}>
        {latest
          ? Platform.OS === 'ios'
            ? "Opens the App Store page. The simulator can't load store pages, so it may close at once."
            : 'Play offers this update.'
          : `Play's in-app update only runs for apps installed from Play; this build isn't. Play said: error ${failure?.match(/-\d+/)?.[0] ?? failure}.`}
      </Text>
      {latest ? (
        <Pressable
          onPress={open}
          accessibilityRole="button"
          style={({ pressed }) => [styles.button, { backgroundColor: c.brand, opacity: pressed ? 0.7 : 1 }]}
        >
          <Text style={[styles.buttonText, { color: c.buttonText }]}>{Platform.OS === 'ios' ? 'Open App Store' : 'Update'}</Text>
        </Pressable>
      ) : null}
    </View>
  );
}

type DataValues = { title: string; checkout: string; revision: string; refresh: string };

/** A config value and a flag from @sohantalukder/patchpilot-react-native-data, refreshed once at launch. */
function DataCard({ c }: { c: typeof light }) {
  const [v, setV] = useState<DataValues | null>(null);
  useEffect(() => {
    const read = async (refresh: string) => {
      const flag = await PatchPilotData.flag('checkout.v2');
      setV({
        title: (await PatchPilotData.getString('home.title')) ?? '—',
        checkout: flag ? `variant ${flag.variant}` : 'no flag (defaults)',
        revision: (await PatchPilotData.revisionId())?.slice(0, 8) ?? 'embedded defaults',
        refresh,
      });
    };
    read('refreshing…');
    const sub = PatchPilotData.addChangeListener(() => read('new revision'));
    PatchPilotData.refresh().then(r => read([r.status, r.error].filter(Boolean).join(' ')));
    return () => sub.remove();
  }, []);
  return (
    <View style={[styles.card, styles.list, { backgroundColor: c.card, borderColor: c.rule }]}>
      <Row c={c} name="home.title" value={v?.title ?? '—'} />
      <Row c={c} name="checkout.v2" value={v?.checkout ?? '—'} />
      <Row c={c} name="Data revision" value={v?.revision ?? '—'} />
      <Row c={c} name="Data refresh" value={v?.refresh ?? '—'} last />
    </View>
  );
}

/** Consent and two errors through @sohantalukder/patchpilot-react-native-monitor, started in index.js. */
function MonitorCard({ c }: { c: typeof light }) {
  const [active, setActive] = useState<boolean | null>(null);
  const [granted, setGranted] = useState(false);
  const [capturing, setCapturing] = useState(false);
  const [pin, setPin] = useState('');
  const [sent, setSent] = useState<string | null>(null);
  useEffect(() => {
    // Start runs once per process, so this only reads what index.js got.
    Monitor.start({ sendDebug: true }).then(setActive);
  }, []);
  const consent = (on: boolean) => {
    Monitor.setConsent(on ? 'granted' : 'refused');
    setGranted(on);
  };
  // The app must show users that the screen may be captured (App Store 2.5.14, Google Play user data policy).
  const screenshots = (on: boolean) => {
    if (on) Monitor.startCapture();
    else Monitor.stopCapture();
    setCapturing(on);
  };
  const capture = () => {
    Monitor.addStep('Tapped Capture an error');
    Monitor.captureError(new Error('Checkout failed', { cause: new TypeError('Payment response had no total') }));
    setSent('Captured a handled error with its cause.');
  };
  // An error nobody catches: in a release build it ends the app, after the monitor has written it to disk.
  const crash = () => {
    Monitor.addStep('Tapped Throw an uncaught error');
    setTimeout(() => {
      throw new RangeError('Demo uncaught error from the Monitoring card');
    }, 0);
  };
  const test = () => {
    Monitor.sendTestError();
    setSent('Sent PatchPilotTestError.');
  };
  return (
    <View style={[styles.card, styles.banner, { backgroundColor: c.card, borderColor: c.rule }]}>
      <Row c={c} name="Monitoring" value={active == null ? '—' : active ? 'on' : 'off (no embedded file?)'} />
      <View style={styles.row}>
        <Text style={[styles.rowName, { color: c.muted }]}>Consent granted</Text>
        <Switch value={granted} onValueChange={consent} trackColor={{ true: c.brand }} accessibilityLabel="Consent granted" />
      </View>
      <View style={styles.row}>
        <Text style={[styles.rowName, { color: c.muted }]}>Screenshots with errors</Text>
        <Switch value={capturing} onValueChange={screenshots} trackColor={{ true: c.brand }} accessibilityLabel="Screenshots with errors" />
      </View>
      {capturing ? <Text style={[styles.note, { color: c.muted }]}>Screen capture is on: errors send this screen, and the 30 seconds before, with text and images masked.</Text> : null}
      <TextInput
        value={pin}
        onChangeText={setPin}
        secureTextEntry
        placeholder="Card PIN (always masked)"
        placeholderTextColor={c.muted}
        accessibilityLabel="Card PIN"
        style={[styles.button, styles.secondary, { borderColor: c.rule, color: c.text }]}
      />
      <SecondaryButton c={c} title="Send test error" onPress={test} />
      <SecondaryButton c={c} title="Capture an error" onPress={capture} />
      <SecondaryButton c={c} title="Throw an uncaught error" onPress={crash} />
      <SecondaryButton c={c} title="Freeze for 20 seconds (ANR)" onPress={() => NativeModules.DemoExits.freeze()} />
      <SecondaryButton c={c} title="Native crash (SIGSEGV)" onPress={() => NativeModules.DemoExits.nativeCrash()} />
      {sent ? (
        <Text style={[styles.note, { color: c.muted }]} accessibilityLiveRegion="polite">
          {sent} {granted ? '' : 'It waits on the device until consent is granted.'}
        </Text>
      ) : null}
    </View>
  );
}

function SecondaryButton({ c, title, onPress }: { c: typeof light; title: string; onPress: () => void }) {
  return (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      style={({ pressed }) => [styles.button, styles.secondary, { borderColor: c.rule, opacity: pressed ? 0.7 : 1 }]}
    >
      <Text style={[styles.buttonText, { color: c.text }]}>{title}</Text>
    </Pressable>
  );
}

function Row({ c, name, value, last = false }: { c: typeof light; name: string; value: string; last?: boolean }) {
  return (
    <View style={[styles.row, !last && { borderBottomColor: c.rule, borderBottomWidth: StyleSheet.hairlineWidth }]}>
      <Text style={[styles.rowName, { color: c.muted }]}>{name}</Text>
      <Text style={[styles.rowValue, { color: c.text }]} numberOfLines={1}>
        {value}
      </Text>
    </View>
  );
}

function Outcome({ c, result, pending, running }: { c: typeof light; result: CheckResult; pending: string | null; running: string | null }) {
  const copy: Record<string, [string, string]> = {
    update_available: ['Update downloaded. Close and reopen the app to use it.', c.ok],
    withdrawn: ['The update was withdrawn. The next start uses the store build.', c.text],
    no_update: ["You're up to date.", c.text],
    quarantined: ['An update is available but was set aside after it failed here.', c.bad],
    temporarily_unavailable: ['Updates are unavailable right now. Try again later.', c.muted],
    disabled: ['Updates are off in this build.', c.muted],
  };
  // Nothing newer on the server, but an update already downloaded: the restart is what's left to do.
  // A newer rollout step for the update already running changes nothing on screen.
  const key =
    result.status === 'no_update' && pending && pending !== running ? 'update_available'
    : result.status === 'update_available' && result.updateId === running ? 'no_update'
    : result.status;
  const [text, color] = copy[key] ?? [`Couldn't check (${result.error ?? 'error'}).`, c.bad];
  return (
    <Text style={[styles.outcome, { color }]} accessibilityLiveRegion="polite">
      {text}
    </Text>
  );
}

const short = (id: string) => id.slice(0, 8);

const styles = StyleSheet.create({
  page: { paddingHorizontal: 20, gap: 16 },
  brandRow: { flexDirection: 'row', alignItems: 'center', gap: 10, marginBottom: 8 },
  mark: { width: 28, height: 28, borderRadius: 8, alignItems: 'center', justifyContent: 'center' },
  markGlyph: { color: '#fff', fontSize: 18, fontWeight: '800', marginTop: 4 },
  brandName: { fontSize: 16, fontWeight: '600', letterSpacing: -0.2 },
  badge: { width: 48, height: 48, position: 'absolute', top: 20, right: 20 },
  card: { borderRadius: 16, borderWidth: StyleSheet.hairlineWidth, padding: 20 },
  eyebrow: { fontSize: 13, fontWeight: '500' },
  label: { fontSize: 32, fontWeight: '700', letterSpacing: -0.8, marginTop: 4 },
  sourceRow: { flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 10 },
  dot: { width: 8, height: 8, borderRadius: 4 },
  source: { fontSize: 15, fontWeight: '500' },
  list: { paddingVertical: 4 },
  row: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', gap: 16, minHeight: 48 },
  rowName: { fontSize: 15 },
  rowValue: { fontSize: 15, fontWeight: '500', fontVariant: ['tabular-nums'], flexShrink: 1 },
  button: { minHeight: 52, borderRadius: 14, flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 10 },
  buttonText: { fontSize: 16, fontWeight: '600' },
  secondary: { borderWidth: StyleSheet.hairlineWidth },
  outcome: { fontSize: 15, lineHeight: 21, textAlign: 'center' },
  note: { fontSize: 13, lineHeight: 19, textAlign: 'center' },
  left: { textAlign: 'left' },
  banner: { gap: 10 },
  bannerTitle: { fontSize: 17, fontWeight: '600' },
});
