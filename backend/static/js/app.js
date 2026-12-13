// CrestArena PWA entry point.
import { get, post, quietGet, setTokenProvider, currentToken } from './api.js';
import { initAuth, getToken, renderAuth } from './auth.js';
import { store } from './store.js';
import { html, ic, money, toast, $ } from './ui.js';
import { route, startRouter, onRouteChange, navigate } from './router.js';
import * as rt from './realtime.js';
import { registerSW, syncPushSubscription, setBadge } from './pwa.js';
import { cookieNotice, needsConsent, consentGate } from './consent.js';
import { captureInvite, applyPendingInvite, pendingInvite } from './invite.js';
import { renderLanding } from './landing.js';
import { rememberNext, restoreNext, deepLink, nextNotice, setNextName } from './next.js';
import { API_BASE } from './api.js';
import './typing.js';
import { sk } from './skeletons.js';
import { render as rerender } from './router.js';
import { installPullToRefresh } from './pull.js';
import { matchSound, chatSound, matchBanner } from './alert.js';
import { chatVisible } from './chat.js';
import { cupChatVisible, threadVisible } from './social.js';

captureInvite();

setTokenProvider(getToken);

route('/', () => import('./pages/home.js'), { tab: 'home', skeleton: sk.home });
route('/play', () => import('./pages/play.js'), { tab: 'play', skeleton: sk.play });
route('/match/:id', () => import('./pages/match.js'), { tab: 'play', skeleton: sk.match });
route('/tournaments', () => import('./pages/tournaments.js'), { tab: 'tournaments', skeleton: sk.tournaments });
route('/tournaments/:id', () => import('./pages/tournament.js'), { tab: 'tournaments', skeleton: sk.tournament });
route('/wallet', () => import('./pages/wallet.js'), { tab: 'wallet', skeleton: sk.wallet });
route('/profile', () => import('./pages/profile.js'), { tab: 'profile', skeleton: sk.profile });
route('/notifications', () => import('./pages/notifications.js'), { skeleton: sk.notifications });
route('/watch', () => import('./pages/watch.js'), { tab: 'home', skeleton: sk.watch });
route('/watch/:id', () => import('./pages/watch.js'), { tab: 'home', skeleton: sk.watch });
route('/membership', () => import('./pages/membership.js'), { tab: 'tournaments', skeleton: sk.wallet });
route('/support', () => import('./pages/support.js'), { tab: 'profile', skeleton: sk.notifications });
route('/teams', () => import('./pages/teams.js'), { tab: 'play', skeleton: sk.notifications });
route('/admin/users/:id', () => import('./pages/adminuser.js'), { tab: 'profile', skeleton: sk.notifications });
route('/clips', () => import('./pages/clips.js'), { tab: 'home', skeleton: sk.notifications });
route('/communities', () => import('./pages/communities.js'), { tab: 'home', skeleton: sk.notifications });
route('/communities/:game', () => import('./pages/communities.js'), { tab: 'home', skeleton: sk.notifications });
route('/players/:id', () => import('./pages/player.js'), { tab: 'profile', skeleton: sk.notifications });
route('/messages', () => import('./pages/messages.js'), { tab: 'profile', skeleton: sk.notifications });
route('/messages/:uid', () => import('./pages/messages.js'), { tab: 'profile', skeleton: sk.notifications });
route('/admin', () => import('./pages/admin.js'), { skeleton: sk.admin });
route('/join/:code', () => import('./pages/home.js'), { tab: 'home', skeleton: sk.home });

const root = document.getElementById('root');
let shellMounted = false;

// ── Data refreshers (used by pages and realtime events) ─────────────
export async function refreshProfile() {
  const { profile, location, homeSwitch } = await get('/me');
  store.set({ profile, location: location || null, homeSwitch: homeSwitch || null });
  return profile;
}
export async function refreshCurrent() {
  const { match } = await quietGet('/matches/current').catch(() => ({ match: null }));
  store.set({ current: match });
  return match;
}
export async function refreshUnread() {
  const { unread } = await quietGet('/notifications').catch(() => ({ unread: 0 }));
  store.set({ unread });
  setBadge(unread);
}
// Unread direct messages (the chat icon in the top bar).
export async function refreshDMUnread() {
  const { unread } = await quietGet('/dm').catch(() => ({ unread: 0 }));
  store.set({ dmUnread: unread || 0 });
}
export const refreshAll = () => Promise.all([refreshProfile(), refreshCurrent(), refreshUnread(), refreshDMUnread()]);

// ── Shell ───────────────────────────────────────────────────────────
const TABS = [
  ['home', '/', 'home', 'Home'],
  ['play', '/play', 'swords', 'Play'],
  ['tournaments', '/tournaments', 'trophy', 'Compete'],
  ['wallet', '/wallet', 'wallet', 'Wallet'],
  ['profile', '/profile', 'user', 'Profile'],
];
// Extra links in the computer sidebar (phones reach these from Home and Profile).
const SIDE = [
  ['/communities', 'users', 'Communities'],
  ['/watch', 'tv', 'Live'],
  ['/clips', 'image', 'Clips'],
  ['/messages', 'chat', 'Messages'],
];

function mountShell() {
  if (shellMounted) return;
  shellMounted = true;
  root.innerHTML = String(html`
    <div class="app">
      <header class="appbar">
        <a href="/" aria-label="CrestArena home"><img class="brand" src="/icons/wordmark.png" alt="CrestArena" height="22"></a>
        <div class="spacer"></div>
        <a class="icon-btn" href="/messages" aria-label="Messages" id="dmbtn">${ic('chat')}<span class="count" hidden></span></a>
        <a class="icon-btn" href="/notifications" aria-label="Notifications" id="bell">${ic('bell')}<span class="count" hidden></span></a>
        <a class="balance-pill num" href="/wallet" aria-label="Wallet balance"><span id="balance">—</span><span class="plus">${ic('plus')}</span></a>
      </header>
      <main id="view" tabindex="-1"></main>
      <nav class="tabbar" aria-label="Main">
        ${TABS.map(([key, href, ico, label]) => html`<a class="tab" href="${href}" data-tab="${key}">${ic(ico)}<span>${label}</span>${key === 'play' ? html`<i class="dot" hidden></i>` : ''}</a>`)}
        <span class="side-label">More</span>
        ${SIDE.map(([href, ico, label]) => html`<a class="tab side-only" href="${href}" data-side="${href}">${ic(ico)}<span>${label}</span></a>`)}
      </nav>
    </div>`);

  onRouteChange((tab) => {
    sendPresence();
    const side = SIDE.find(([href]) => location.pathname.startsWith(href))?.[0];
    document.querySelectorAll('.tab').forEach((t) => {
      const on = side ? t.dataset.side === side : t.dataset.tab === tab;
      t.classList.toggle('active', on);
      if (on) t.setAttribute('aria-current', 'page'); else t.removeAttribute('aria-current');
    });
  });

  store.subscribe(({ profile, unread, current, dmUnread }) => {
    if (!$("#balance")) return;
    if (profile) $("#balance").textContent = money(profile.balance, profile.currency);
    const badge = $('#bell .count');
    badge.hidden = !unread;
    badge.textContent = unread > 9 ? '9+' : unread;
    const dm = $('#dmbtn .count');
    dm.hidden = !dmUnread;
    dm.textContent = dmUnread > 9 ? '9+' : dmUnread;
    const uid = profile?.id;
    const actionNeeded = current && (current.status === 'ready' || (current.status === 'submitted' && current.submittedBy !== uid));
    $('.tab[data-tab=play] .dot').hidden = !actionNeeded;
  });
}

// ── Holiday themes ──────────────────────────────────────────────────
// The holiday script (Doodle logo, greeting, snow, hidden gifts) is ~70 KB, so
// it is only downloaded on holiday dates, once the app is idle. ?holiday=<id>
// previews a theme any day. The matching dates live in holidays.js too.
const EID = { 2026: [[3, 20], [5, 27]], 2027: [[3, 10], [5, 17]], 2028: [[2, 27], [5, 5]], 2029: [[2, 14], [4, 24]], 2030: [[2, 4], [4, 13]], 2031: [[1, 24], [4, 2]], 2032: [[1, 14], [3, 22]] };
function holidayWindow(d = new Date()) {
  const y = d.getFullYear(), t = new Date(y, d.getMonth(), d.getDate()).getTime();
  const near = (m, day, before, after) => { const c = new Date(y, m - 1, day).getTime(); return t >= c - before * 864e5 && t <= c + after * 864e5; };
  const md = (m1, d1, m2, d2) => t >= new Date(y, m1 - 1, d1).getTime() && t <= new Date(y, m2 - 1, d2).getTime();
  const a = y % 19, b = Math.floor(y / 100), c = y % 100, h = (19 * a + b - Math.floor(b / 4) - Math.floor((b - Math.floor((b + 8) / 25) + 1) / 3) + 15) % 30;
  const l = (32 + 2 * (b % 4) + 2 * Math.floor(c / 4) - h - (c % 4)) % 7, m = Math.floor((a + 11 * h + 22 * l) / 451);
  const easter = [Math.floor((h + l - 7 * m + 114) / 31), ((h + l - 7 * m + 114) % 31) + 1];
  const nov1 = new Date(y, 10, 1).getDay(), bf = 1 + ((4 - nov1 + 7) % 7) + 22;
  return md(12, 1, 12, 31) || md(1, 1, 1, 3) || md(2, 12, 2, 15) || md(3, 4, 3, 7) || md(9, 30, 10, 2) || near(easter[0], easter[1], 2, 1)
    || near(11, bf, 0, 3) || (EID[y] || []).some(([mo, da]) => near(mo, da, 1, 2));
}
// Tell admins which page this player is on (the "who's online" list).
function sendPresence() {
  const app = window.matchMedia?.('(display-mode: standalone)').matches ? 'App' : 'Web';
  const kind = /Mobi|Android|iPhone/i.test(navigator.userAgent) ? 'phone' : 'computer';
  rt.send('presence', { path: location.pathname, device: `${app} · ${kind}` });
}

// An admin signed this player out (or banned them): sign out on this device.
let signingOut = false;
async function forceSignOut() {
  if (signingOut) return;
  signingOut = true;
  const { signOut } = await import('./auth.js');
  toast('You were signed out. Please sign in again.', 'info');
  setTimeout(() => signOut(), 1200);
}
document.addEventListener('force-signout', forceSignOut);

// Notice banner (owner) and account restriction, under the top bar.
function drawBanners() {
  const { notice, profile } = store.get();
  let el = document.querySelector('.app-banners');
  const r = profile?.restriction;
  const blocked = r && (r.banned || (r.suspendedUntil && new Date(r.suspendedUntil) > new Date()));
  const muted = r && r.mutedUntil && new Date(r.mutedUntil) > new Date();
  const items = [];
  if (blocked) items.push(html`<div class="app-banner danger">${ic('alert')}<span>${r.banned ? 'Your account is banned.' : `Your account is suspended until ${new Date(r.suspendedUntil).toLocaleString()}.`}${r.reason ? ` Reason: ${r.reason}.` : ''} <a href="/support">Contact support</a></span></div>`);
  else if (muted) items.push(html`<div class="app-banner warn">${ic('chat')}<span>You can't send chat messages until ${new Date(r.mutedUntil).toLocaleString()}.</span></div>`);
  if (notice) items.push(html`<div class="app-banner">${ic('info')}<span>${notice}</span></div>`);
  if (!items.length) { el?.remove(); return; }
  if (!el) { el = document.createElement('div'); el.className = 'app-banners'; document.querySelector('.appbar')?.insertAdjacentElement('afterend', el); }
  el.innerHTML = String(html`${items}`);
}
store.subscribe(drawBanners);

function loadHolidays() {
  if (store.get().holidaysEnabled === false) return;
  const preview = /[?&]holiday=/.test(location.search);
  if (!preview && !holidayWindow()) return;
  window.CrestHolidaysConfig = { brand: 'crestarena' };
  const go = () => import('./holidays.js').catch(() => {});
  if ('requestIdleCallback' in window) requestIdleCallback(go, { timeout: 4000 }); else setTimeout(go, 1500);
}

// ── Realtime ────────────────────────────────────────────────────────
function wireRealtime() {
  rt.connect(currentToken);
  // Only show "Reconnecting…" when the connection is really down for a few
  // seconds while the app is on screen, not on every quick reconnect.
  let barTimer = null;
  rt.on('status', (s) => {
    clearTimeout(barTimer);
    if (s === 'offline') {
      barTimer = setTimeout(() => {
        if ($('.connection') || document.visibilityState !== 'visible') return;
        const bar = document.createElement('div');
        bar.className = 'connection';
        bar.textContent = navigator.onLine === false ? 'No internet connection' : 'Reconnecting…';
        document.body.append(bar);
      }, 4000);
    } else if (s === 'online') $('.connection')?.remove();
  });
  // Back from the background: refresh what may have changed while away.
  rt.on('resume', () => {
    refreshUnread(); refreshProfile(); refreshCurrent();
    document.dispatchEvent(new CustomEvent('app_resume'));
  });
  rt.on('notification', (n) => {
    if (n.type === 'match_ping') {
      // "I'm ready" alert: the match sound and a big banner, not a small toast.
      matchSound();
      matchBanner({ title: n.title, message: n.message, url: n.metadata?.url });
    } else toast(n.message, 'info', n.title);
    refreshUnread();
    if (/deposit|withdrawal|result_confirmed|tournament_finished|challenge_expired|match_void/.test(n.type)) refreshProfile();
    if (/result|challenge|match|tournament/.test(n.type)) refreshCurrent();
  });
  rt.on('match_update', (m) => {
    const me = store.get().profile?.id;
    if (m.homeId === me || m.awayId === me) refreshCurrent();
    document.dispatchEvent(new CustomEvent('match_update', { detail: m }));
  });
  rt.on('match_room', (d) => document.dispatchEvent(new CustomEvent('match_room', { detail: d })));
  rt.on('push_test', (d) => document.dispatchEvent(new CustomEvent('push_test', { detail: d })));
  rt.on('force_logout', () => forceSignOut());
  rt.on('status', (s) => { if (s === 'online') setTimeout(sendPresence, 800); });
  rt.on('match_chat', (d) => {
    document.dispatchEvent(new CustomEvent('match_chat', { detail: d }));
    const msg = d?.message;
    if (!msg || msg.kind !== 'text' || msg.userId === store.get().profile?.id) return;
    chatSound();
    if (!chatVisible(d.matchId)) {
      const text = msg.body.length > 90 ? msg.body.slice(0, 90) + '…' : msg.body;
      matchBanner({ title: 'New message from your opponent', message: text, url: '/match/' + d.matchId, chat: true });
    }
  });
  rt.on('cup_chat', (d) => {
    document.dispatchEvent(new CustomEvent('cup_chat', { detail: d }));
    const msg = d?.message;
    if (!msg || msg.userId === store.get().profile?.id || cupChatVisible(d.tournamentId)) return;
    chatSound();
    matchBanner({ title: `${msg.username} in cup chat`, message: msg.body.length > 90 ? msg.body.slice(0, 90) + '…' : msg.body, url: `/tournaments/${d.tournamentId}?tab=chat`, chat: true });
  });
  rt.on('dm', (d) => {
    document.dispatchEvent(new CustomEvent('dm', { detail: d }));
    const msg = d?.message;
    if (!msg || !d.from) return; // my own message, echoed to my other devices
    if (threadVisible(d.from)) return;
    refreshDMUnread();
    chatSound();
    matchBanner({ title: `Message from ${msg.username}`, message: msg.body.length > 90 ? msg.body.slice(0, 90) + '…' : msg.body, url: '/messages/' + d.from, chat: true });
  });
  navigator.serviceWorker?.addEventListener('message', (e) => {
    if (e.data?.type === 'push') { refreshUnread(); refreshDMUnread(); }
  });
}

// Away from home (e.g. a Ghana player in Nigeria): offer to pay in the local
// currency for this visit. Asked once per session; the choice can be changed in
// Profile → Payment currency.
async function travelPrompt() {
  const { profile, location } = store.get();
  const local = location?.currency;
  if (!location?.country || !local || local === profile.currency || !['NGN', 'GHS'].includes(local)) return;
  if (profile.country && profile.country === location.country) return; // at home: never ask
  try { if (sessionStorage.getItem('crestarena.travelAsked')) return; sessionStorage.setItem('crestarena.travelAsked', '1'); } catch { return; }
  const names = { NGN: ['Nigeria', 'naira'], GHS: ['Ghana', 'cedis'] };
  const { confirmSheet } = await import('./ui.js');
  const yes = await confirmSheet({
    title: `You're in ${names[local][0]}`,
    message: `Pay in ${names[local][1]} while you're here? Your wallet stays in ${profile.currency}; payments are converted at today's rate (3% exchange margin). You can change this any time in Profile → Payment currency.`,
    confirm: `Pay in ${names[local][1]}`,
  });
  if (yes) { try { sessionStorage.setItem('crestarena.payCurrency', local); } catch { /* private mode */ } }
}

// Paystack returns here after the hosted checkout (?deposit=ref).
async function handleDepositReturn() {
  const ref = new URLSearchParams(location.search).get('deposit');
  if (!ref) return;
  // Back to the page the payment started from (a cup, a match...), else the wallet.
  let back = '/wallet';
  try { back = sessionStorage.getItem('crestarena.afterPay') || back; sessionStorage.removeItem('crestarena.afterPay'); } catch { /* private mode */ }
  try {
    const { status } = await post('/wallet/deposit/verify', { reference: ref });
    if (status !== 'paid' && status !== 'pending') back = '/wallet';
    navigate(back, { replace: true });
    if (status === 'paid') toast('Your payment went through.', 'ok', 'Payment received');
    else if (status === 'pending') toast("We're confirming your payment. Your balance updates automatically.", 'info');
    else toast('The payment was not completed.', 'err');
    refreshProfile();
  } catch (e) { navigate('/wallet', { replace: true }); toast(e.message, 'err'); }
}

// "Sign in and we'll open this cup for you" (with the cup's name when it's public).
function showNextNotice(path) {
  const put = (name) => {
    setNextName(name);
    const el = root.querySelector('.next-notice');
    if (el) el.innerHTML = String(nextNotice(path, name));
  };
  const cup = path.match(/^\/tournaments\/([^/?]+)/)?.[1];
  if (cup) fetch(API_BASE + '/api/public/tournaments').then((r) => r.json())
    .then(({ tournaments = [] }) => { const t = tournaments.find((x) => x.id === cup); if (t) put(t.name); }).catch(() => {});
}

// ── Boot ────────────────────────────────────────────────────────────
async function onUser(user) {
  if (!user) {
    shellMounted = false;
    rt.disconnect();
    store.set({ user: null, profile: null, current: null, unread: 0 });
    // Visitors see the front page (what we offer, live cups); invite links and
    // ?signin go straight to the account form.
    // A link to a cup, match, player... goes straight to the account form, and
    // that page opens as soon as they're in.
    const link = deepLink();
    if (link) {
      rememberNext(link);
      renderAuth(root, pendingInvite() ? 'signup' : 'signin');
      showNextNotice(link);
    } else if (pendingInvite() || /[?&]signin\b/.test(location.search)) renderAuth(root);
    else renderLanding(root);
    loadHolidays();
    cookieNotice(true);
    return;
  }
  store.set({ user });
  // Skeleton of the whole app while we sign in. On the free hosting plan the
  // server may be asleep, so after a few seconds explain the wait.
  root.innerHTML = String(sk.shell());
  const wake = setTimeout(() => { const w = root.querySelector('.sk-wake'); if (w) w.hidden = false; }, 6000);
  try {
    const [{ games }, { settings }] = await Promise.all([get('/games'), get('/settings'), refreshProfile()]);
    store.set({ games, stakingEnabled: !!settings?.stakingEnabled, bountyEnabled: !!settings?.bountyEnabled, hostCupsEnabled: !!settings?.hostCupsEnabled, hostFeePercent: settings?.hostFeePercent ?? 20,
      teamsEnabled: settings?.teamsEnabled !== false, holidaysEnabled: settings?.holidaysEnabled !== false, clipsEnabled: settings?.clipsEnabled !== false, notice: settings?.notice || '' });
    quietGet('/payments/geo').then((g) => store.set({ payCurrencies: g.payCurrencies || [] })).catch(() => {});
  } catch (e) {
    root.innerHTML = String(html`<div class="auth center"><div class="h2">Can't reach CrestArena</div>
      <p class="muted" style="margin:8px 0 20px">${e.message}</p><button class="btn primary" onclick="location.reload()">Try again</button></div>`);
    return;
  }
  clearTimeout(wake);
  mountShell();
  drawBanners();
  wireRealtime();
  installPullToRefresh(async () => { await Promise.all([refreshProfile(), refreshCurrent(), refreshUnread()]); await rerender(); });
  restoreNext(); // a link they opened before signing in
  await startRouter();
  loadHolidays();
  refreshCurrent();
  refreshUnread();
  refreshDMUnread();
  handleDepositReturn();
  travelPrompt();
  syncPushSubscription();
  applyPendingInvite();
  if (new URLSearchParams(location.search).get('open') === 'current' && store.get().current) navigate('/match/' + store.get().current.id);

  const profile = store.get().profile;
  if (needsConsent(profile)) consentGate(profile, () => { refreshProfile(); cookieNotice(); });
  else cookieNotice();
}

registerSW();

// Local development only: ?dev=alice signs in as a test user against a server
// running without Firebase (the server rejects dev tokens in production).
const isLocal = ['localhost', '127.0.0.1'].includes(location.hostname);
const devUser = isLocal && (new URLSearchParams(location.search).get('dev') || sessionStorage.getItem('crestarena.dev'));
if (devUser) {
  sessionStorage.setItem('crestarena.dev', devUser);
  setTokenProvider(async () => 'dev:' + devUser);
  onUser({ uid: 'dev-' + devUser });
} else {
  initAuth(onUser);
}
