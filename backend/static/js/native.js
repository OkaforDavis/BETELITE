// The CrestArena Android app (downloaded from crestarena.com, not Google Play)
// shows this site and adds window.CrestNative: native notifications with our
// own sounds, Google sign-in, battery settings. This file is the website's
// side of that bridge, plus the "Get the Android app" sheet for browsers.
import { quietPost } from './api.js';
import { html, ic, sheet, sheetHead } from './ui.js';

const N = window.CrestNative || null;
export const inApp = !!N;
export const isAndroid = /Android/i.test(navigator.userAgent);

export function nativeInfo() {
  try { return JSON.parse(N.info()); } catch { return {}; }
}

// Calls that answer later: the app calls window.__crestNative.resolve(id, ok, value).
const waiting = {};
window.__crestNative = {
  resolve(id, ok, value) {
    const w = waiting[id];
    if (!w) return;
    delete waiting[id];
    if (ok) w.res(value); else w.rej(new Error(value || 'Cancelled'));
  },
  // Things the app tells the page on its own (e.g. "live_stopped").
  event(name, detail) { window.dispatchEvent(new CustomEvent('crestnative:' + name, { detail })); },
};
function call(method, ...args) {
  return new Promise((res, rej) => {
    const id = Math.random().toString(36).slice(2);
    waiting[id] = { res, rej };
    try { N[method](id, ...args); } catch (e) { delete waiting[id]; rej(e); }
  });
}

export const appGoogleSignIn = () => call('googleSignIn'); // → Google ID token
export const appAskNotifications = () => call('requestNotifications'); // → true/false

// Tell the server how to reach this phone: Google's delivery (FCM token), or
// a key for the app's backup connection on phones without Google services.
let registered = false;
export async function registerAppPush(force = false) {
  if (!N || (registered && !force)) return null;
  try {
    const r = await call('pushToken');
    if (r.kind === 'fcm' && r.token) {
      const { key } = await quietPost('/notifications/device', { kind: 'fcm', token: r.token });
      if (key) try { N.setDeviceKey(key); } catch { /* app 1.0 */ } // lets notification buttons work
    } else {
      const { key } = await quietPost('/notifications/device', { kind: 'socket' });
      if (key) { N.setSocketKey(key); try { N.setDeviceKey(key); } catch { /* app 1.0 */ } }
    }
    registered = true;
    return r.kind;
  } catch { return null; }
}

export async function appSignOut() {
  if (!N) return;
  const { token, deviceKey } = nativeInfo();
  for (const t of [token, deviceKey]) if (t) await quietPost('/notifications/device/remove', { token: t }).catch(() => {});
  try { N.signOut(); } catch { /* old app */ }
  registered = false;
}

export const appRequestBattery = () => N?.requestBattery();
// Allowed to run without battery limits (phones that close background apps leave it alone).
export const appBatteryOk = () => !N || nativeInfo().battery !== false;
// How the app's live screen stream is doing (app 1.4.2+): {} when unknown.
// Full-screen video (app 1.4.3+): turn the phone sideways. False when the app can't.
export const appSetLandscape = (on) => { try { if (typeof N?.setLandscape !== 'function') return false; N.setLandscape(!!on); return true; } catch { return false; } };

export const appStreamHealth = () => { try { return JSON.parse(N?.streamHealth?.() || '{}'); } catch { return {}; } };

// Go live → Screen inside the app (app 1.2+): the app streams the phone's screen itself.
export const appCanStreamScreen = () => !!N && !!nativeInfo().screenStream && typeof N.startScreenStream === 'function';
export const appLiveStream = () => (N ? nativeInfo().live || '' : '');
export const appCanFaceCam = () => appCanStreamScreen() && !!nativeInfo().faceCam; // app 1.3+
// Answers { camera: true/false } (app 1.3+) or true (app 1.2).
export const appStartScreenStream = ({ url, token, streamId, appKey, title, camera }) => appCanFaceCam()
  ? call('startScreenStream', url, token, streamId, appKey, title || '', !!camera)
  : call('startScreenStream', url, token, streamId, appKey, title || '');
export const appCanOpenDnd = () => !!N && typeof N.openDnd === 'function'; // app 1.3.1+
export const appOpenDnd = () => { try { N?.openDnd(); } catch { /* old app */ } };
export const appSetStreamCamera = (on) => { try { N?.setStreamCamera(!!on); } catch { /* app 1.2 */ } };
export const appStopScreenStream = () => { try { N?.stopScreenStream(); } catch { /* old app */ } };
export const appSetBadge = (n) => { try { N?.setBadge(n | 0); } catch { /* app 1.0 */ } };

// A small buzz on the taps that matter (main buttons, tabs, chips), like a native app.
if (N) {
  document.addEventListener('click', (e) => {
    if (e.target.closest?.('.btn.primary, .btn.danger, .tabbar a, .seg button, [data-haptic]')) { try { N.haptic(); } catch { /* app 1.0 */ } }
  }, { capture: true, passive: true });
}
export const appNotificationSettings = () => N?.openNotificationSettings();
export const appSettings = () => N?.openAppSettings();
export const appPlaySound = (name) => N?.playSound(name || 'gling');

// ── Download (for Android browsers) ────────────────────────────
let releaseP = null;
// The published APK's details, or null before the first release.
export function appRelease() {
  if (inApp || !isAndroid) return Promise.resolve(null);
  releaseP ||= fetch('/download/android.json', { cache: 'no-cache' }).then((r) => (r.ok ? r.json() : null)).catch(() => null);
  return releaseP;
}

export function appDownloadSheet(rel) {
  sheet(String(html`${sheetHead('Get the CrestArena app', 'The loudest, most reliable alerts on Android: our own sound, even when the app is closed.')}
    <ul class="checklist">
      <li class="ok">${ic('bellRing')}<span>Match alerts, every chat message and admin alerts with the CrestArena "gling" sound.</span></li>
      <li class="ok">${ic('shield')}<span>Same account, same wallet. Free, and only from <b>crestarena.com</b> (it's not on the Play Store).</span></li>
      <li class="ok">${ic('phone')}<span>Small download: ${rel?.sizeMB ? rel.sizeMB + ' MB' : 'about 1 MB'}${rel?.versionName ? ` · version ${rel.versionName}` : ''}.</span></li>
    </ul>
    <div class="h3" style="margin-top:16px">How to install</div>
    <ol class="guide-steps">
      <li>Tap <b>Download the app</b> below.</li>
      <li>When it finishes, tap <b>Open</b> (or find <b>CrestArena.apk</b> in Downloads).</li>
      <li>If your phone asks, allow <b>Install unknown apps</b> for Chrome, then go back and tap <b>Install</b>.</li>
      <li>If Play Protect warns that it doesn't know the app, tap <b>More details → Install anyway</b>. That warning shows for every app that isn't from the Play Store.</li>
      <li>Open CrestArena, sign in, and allow notifications.</li>
    </ol>
    <div class="sheet-actions"><a class="btn primary block" href="/download/android" download>${ic('download')} Download the app</a>
      <p class="hint center">Only download CrestArena from crestarena.com.</p></div>`), { label: 'Get the CrestArena app' });
}
