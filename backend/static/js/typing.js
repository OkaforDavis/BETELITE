// Keeps what a player is typing in a chat box when the page redraws (a new
// message, a refresh of who's online, a reload after "New version"). Chat
// boxes opt in with data-keep="<unique key>". The text is restored, and if
// the box had the keyboard, the new box gets it back with the cursor at the end.
const KEY = 'crest-drafts';
const drafts = (() => { try { return new Map(Object.entries(JSON.parse(sessionStorage.getItem(KEY) || '{}'))); } catch { return new Map(); } })();
let focusKey = null; // the chat box that has the keyboard

const save = () => { try { sessionStorage.setItem(KEY, JSON.stringify(Object.fromEntries(drafts))); } catch { /* private mode */ } };
const keyOf = (el) => (el instanceof HTMLElement && el.dataset.keep) || null;

document.addEventListener('input', (e) => {
  const k = keyOf(e.target);
  if (!k) return;
  if (e.target.value) drafts.set(k, e.target.value); else drafts.delete(k);
  save();
}, true);

// Sent: forget the draft (if sending fails the text is still in the box and
// the next keystroke saves it again).
document.addEventListener('submit', (e) => {
  const box = e.target.querySelector?.('[data-keep]');
  if (box) { drafts.delete(box.dataset.keep); save(); }
}, true);

document.addEventListener('focusin', (e) => { focusKey = keyOf(e.target); }, true);
document.addEventListener('focusout', (e) => {
  const el = e.target;
  // A box removed by a redraw keeps focusKey so its replacement gets the keyboard.
  setTimeout(() => { if (el.isConnected && focusKey === keyOf(el)) focusKey = null; }, 0);
}, true);

function restore(box) {
  const k = keyOf(box);
  if (!k) return;
  if (!box.value && drafts.has(k)) box.value = drafts.get(k);
  const active = document.activeElement;
  if (k === focusKey && (!active || active === document.body || !active.isConnected)) {
    box.focus({ preventScroll: true });
    const end = box.value.length;
    try { box.setSelectionRange(end, end); } catch { /* not a text box */ }
  }
}

new MutationObserver((records) => {
  for (const r of records) {
    for (const n of r.addedNodes) {
      if (n.nodeType !== 1) continue;
      if (n.matches?.('[data-keep]')) restore(n);
      n.querySelectorAll?.('[data-keep]').forEach(restore);
    }
  }
}).observe(document.documentElement, { childList: true, subtree: true });
