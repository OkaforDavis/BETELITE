// Social: green "online" dots on players, the cup chat room, and helpers for
// direct messages.
import { get, post, quietPost } from './api.js';
import { store } from './store.js';
import { html, ic, avatar, timeAgo, toastError, skeleton, empty } from './ui.js';

// Wrap an avatar so it can show a green dot when that player has the app open.
export const dotAvatar = (userId, name, url, cls = 'sm') =>
  html`<span class="av-dot" data-online-uid="${userId}">${avatar(name, url, cls)}</span>`;

// Light up the dots inside `root` (one request for all of them).
export async function onlineDots(root) {
  const els = [...root.querySelectorAll('[data-online-uid]')];
  const ids = [...new Set(els.map((e) => e.dataset.onlineUid).filter(Boolean))].slice(0, 200);
  if (!ids.length) return;
  try {
    const { online } = await quietPost('/presence', { ids });
    els.forEach((e) => e.classList.toggle('on', !!online?.[e.dataset.onlineUid]));
  } catch { /* dots are a nice-to-have */ }
}

// A small "Message" button that opens the direct-message thread.
export const dmButton = (userId, label = 'Message') =>
  userId && userId !== store.get().profile?.id
    ? html`<a class="btn ghost sm" href="/messages/${userId}" aria-label="Message">${ic('chat')}${label ? ' ' + label : ''}</a>` : '';

// ── Cup chat room (a tab on the tournament page) ─────────────────────
const cupCache = new Map();

export async function mountCupChat(el, t) {
  const uid = store.get().profile?.id;
  if (!cupCache.has(t.id)) el.innerHTML = String(skeleton(240));
  let chat;
  const draw = () => {
    if (!el.isConnected || !chat) return;
    const online = chat.members.filter((m) => m.online).length;
    const members = [...chat.members].sort((a, b) => (b.online - a.online) || (b.host - a.host));
    el.innerHTML = String(html`<div class="card chat-card cup-chat" data-cupchat="${t.id}">
      <div class="row between" style="gap:8px"><div class="h2">${ic('chat')} Cup chat</div>
        <span class="small ${online ? 'brand-text' : 'muted'} row" style="gap:6px"><span class="live-dot ${online ? 'on' : ''}"></span>${online} online</span></div>
      <div class="member-strip" aria-label="Players">${members.map((m) => html`<a class="member" href="${m.userId === uid ? '#' : '/players/' + m.userId}" title="${m.userId === uid ? 'You' : m.username}">
        <span class="av-dot ${m.online ? 'on' : ''}">${avatar(m.username, m.avatarUrl, 'sm')}</span>
        <span class="tiny ellipsis">${m.userId === uid ? 'You' : m.username}</span>${m.host ? html`<span class="tiny brand-text">Host</span>` : ''}</a>`)}</div>
      <div class="chat-list" id="cup-list" aria-live="polite">${listHTML()}</div>
      ${chat.canSend ? html`<form class="chat-form" id="cup-form" autocomplete="off">
        <input class="input" name="text" data-keep="cup:${t.id}" maxlength="400" placeholder="Message everyone in the cup…" enterkeyhint="send">
        <button class="btn primary" type="submit" aria-label="Send">${ic('send')}</button></form>`
      : html`<p class="small muted center" style="margin-top:10px">This chat is closed.</p>`}
      <p class="tiny faint" style="margin-top:10px">${ic('shield')} Be respectful. No links or phone numbers. Tap a player to see their profile and message them.</p>
    </div>`);
    scroll();
    const form = el.querySelector('#cup-form');
    if (form) form.onsubmit = async (e) => {
      e.preventDefault();
      const input = form.elements.text; const text = input.value.trim(); if (!text) return;
      const btn = form.querySelector('[type=submit]'); btn.disabled = true;
      try { const { message } = await post(`/tournaments/${t.id}/chat`, { text }); add(message); input.value = ''; input.focus(); }
      catch (err) { toastError(err); } finally { btn.disabled = false; }
    };
    el.querySelectorAll('.member[href="#"]').forEach((a) => (a.onclick = (e) => e.preventDefault()));
  };
  const listHTML = () => chat.messages.length
    ? html`${chat.messages.map((m) => html`<div class="msg ${m.userId === uid ? 'me' : ''}">
        ${m.userId === uid ? '' : html`<div class="tiny brand-text" data-player="${m.userId}">${m.username}</div>`}<div class="bubble">${m.body}</div>
        <div class="tiny faint">${timeAgo(m.createdAt)}</div></div>`)}`
    : html`<p class="small muted center" style="padding:18px 8px">No messages yet. Say hi to the other players.</p>`;
  const scroll = () => { const l = el.querySelector('#cup-list'); if (l) l.scrollTop = l.scrollHeight; };
  const add = (m) => {
    if (!chat || chat.messages.some((x) => x.id === m.id)) return;
    chat.messages.push(m);
    const l = el.querySelector('#cup-list');
    if (l) { l.innerHTML = String(listHTML()); scroll(); }
  };
  const onLive = (e) => { if (!el.isConnected) return document.removeEventListener('cup_chat', onLive); if (e.detail?.tournamentId === t.id) add(e.detail.message); };
  document.addEventListener('cup_chat', onLive);
  const refresh = async () => {
    try { ({ chat } = await get(`/tournaments/${t.id}/chat`)); cupCache.set(t.id, true); draw(); }
    catch (e) { if (el.isConnected) el.innerHTML = String(html`<div class="card flat">${empty('chat', "Couldn't load the chat", e.message)}</div>`); }
  };
  await refresh();
  // Keep the online count fresh.
  const timer = setInterval(() => (el.isConnected && el.querySelector('[data-cupchat]') ? document.visibilityState === 'visible' && refresh() : clearInterval(timer)), 45000);
}

// Is this cup's chat on screen right now?
export const cupChatVisible = (tid) => !!document.querySelector(`[data-cupchat="${tid}"]`) && document.visibilityState === 'visible';
// Is the thread with this player on screen right now?
export const threadVisible = (uid) => !!document.querySelector(`[data-thread="${uid}"]`) && document.visibilityState === 'visible';
