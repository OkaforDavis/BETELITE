// Where a visitor was going. Someone who opens a link (a cup, a match, a
// player, a stream) before signing in lands on exactly that page as soon as
// they sign in or sign up, even if the sign-up took a detour.
import { html, ic } from './ui.js';

const KEY = 'crestarena.next';
let nextName = ''; // e.g. the cup's name, when known
export const setNextName = (n) => { nextName = n || ''; };
const MAX_AGE = 2 * 24 * 3600 * 1000;
// Pages worth coming back to (not "/", invite links or the admin area).
const WORTH = /^\/(tournaments|match|players|watch|clips|teams|messages|wallet|membership|support|profile|play|notifications)(\/|\?|$)/;

export function rememberNext(path) {
  if (!WORTH.test(path || '')) return;
  try { localStorage.setItem(KEY, JSON.stringify({ path, at: Date.now() })); } catch { /* private mode */ }
}

export function peekNext() {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) || 'null');
    if (v && Date.now() - v.at < MAX_AGE && WORTH.test(v.path)) return v.path;
  } catch { /* ignore */ }
  return '';
}

export function clearNext() {
  try { localStorage.removeItem(KEY); } catch { /* ignore */ }
}

// The page this visitor opened, if it's one to come back to after sign-in.
export function deepLink() {
  const path = location.pathname + location.search;
  return WORTH.test(path) ? path : '';
}

// Right after sign-in: open the remembered page (unless the address already
// points somewhere specific, e.g. a link opened while signing in).
export function restoreNext() {
  const next = peekNext();
  clearNext();
  if (!next) return;
  const here = location.pathname + location.search;
  if (location.pathname === '/' && !/[?&](deposit|open)=/.test(location.search) && here !== next) history.replaceState({}, '', next);
}

const WHAT = [
  [/^\/tournaments\/[^/?]+/, 'this cup'],
  [/^\/match\//, 'this match'],
  [/^\/players\//, "this player's profile"],
  [/^\/watch\/[^/?]+/, 'this live stream'],
  [/^\/messages\//, 'this chat'],
  [/^\/clips/, 'the clips'],
  [/^\/teams/, 'your team invite'],
  [/^\/wallet/, 'your wallet'],
  [/^\/membership/, 'membership'],
];

// A note on the sign-in screen: "Sign in and we'll open <this cup> for you."
export function nextNotice(path = peekNext(), name = nextName) {
  if (!path) return '';
  const what = name ? html`<b>${name}</b>` : (WHAT.find(([re]) => re.test(path))?.[1] || 'that page');
  return html`<div class="notice brand" style="margin:-12px 0 18px">${ic('zap')}<div class="small"><b>Almost there.</b>
    Sign in or create a free account and we'll open ${what} for you straight away.</div></div>`;
}
