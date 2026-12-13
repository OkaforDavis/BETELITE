// Direct messages: /messages (all conversations) and /messages/:uid (one thread).
// You can message players you share a cup, match or team with, and anyone who
// messaged you first.
import { get, post } from '../api.js';
import { store } from '../store.js';
import { html, ic, avatar, timeAgo, empty, skeleton, toastError, confirmSheet, toast } from '../ui.js';
import { refreshDMUnread } from '../app.js';

export default async function messagesPage(view, { uid: other }) {
  if (other) return thread(view, other);
  view.innerHTML = String(html`<div class="page">
    <div class="h1">Messages</div>
    <p class="muted small" style="margin-top:4px">Chat with players from your cups, matches and teams.</p>
    <div id="convs" style="margin-top:16px">${skeleton(64, 4)}</div></div>`);
  const el = view.querySelector('#convs');
  const draw = async () => {
    try {
      const { conversations } = await get('/dm');
      el.innerHTML = String(conversations.length ? html`<div class="list">${conversations.map((c) => html`<a class="list-row conv ${c.unread ? 'unread' : ''}" href="/messages/${c.userId}" style="color:inherit">
          <span class="av-dot ${c.online ? 'on' : ''}">${avatar(c.username, c.avatarUrl)}</span>
          <div class="grow" style="min-width:0"><div class="row between" style="gap:8px"><div class="h3 ellipsis">${c.username}</div><span class="tiny faint" style="flex:none">${timeAgo(c.at)}</span></div>
            <div class="small ${c.unread ? '' : 'muted'} ellipsis">${c.lastMine ? 'You: ' : ''}${c.last}</div></div>
          ${c.unread ? html`<span class="count-pill">${c.unread}</span>` : ''}</a>`)}</div>`
        : html`<div class="card flat">${empty('chat', 'No messages yet', 'Open a cup and go to Chat, or tap a player in a cup to message them.')}</div>`);
    } catch (e) { el.innerHTML = String(html`<div class="card flat">${empty('alert', "Couldn't load messages", e.message)}</div>`); }
  };
  await draw();
  refreshDMUnread();
  const onLive = () => { if (!el.isConnected) return document.removeEventListener('dm', onLive); draw(); };
  document.addEventListener('dm', onLive);
}

async function thread(view, other) {
  const me = store.get().profile?.id;
  let t;
  view.innerHTML = String(html`<div class="page">${skeleton(400)}</div>`);
  const load = async () => {
    try { ({ thread: t } = await get('/dm/' + encodeURIComponent(other))); }
    catch (e) {
      view.innerHTML = String(html`<div class="page">${empty('alert', "Couldn't open this chat", e.message, html`<a class="btn secondary" href="/messages">${ic('chevronLeft')} Messages</a>`)}</div>`);
      return false;
    }
    refreshDMUnread();
    return true;
  };
  const listHTML = () => t.messages.length
    ? html`${t.messages.map((m) => html`<div class="msg ${m.userId === me ? 'me' : ''}"><div class="bubble">${m.body}</div><div class="tiny faint">${timeAgo(m.createdAt)}</div></div>`)}`
    : html`<p class="small muted center" style="padding:24px 8px">Say hi to ${t.with.username}.</p>`;
  const scroll = () => { const l = view.querySelector('#dm-list'); if (l) l.scrollTop = l.scrollHeight; };
  const draw = () => {
    view.innerHTML = String(html`<div class="page" data-thread="${other}">
      <div class="row" style="gap:12px">
        <a class="icon-btn" href="/messages" aria-label="Back">${ic('chevronLeft')}</a>
        <span class="av-dot ${t.with.online ? 'on' : ''}" data-player="${other}">${avatar(t.with.username, t.with.avatarUrl)}</span>
        <div class="grow" style="min-width:0" data-player="${other}"><div class="h2 ellipsis">${t.with.username}</div>
          <div class="small ${t.with.online ? 'brand-text' : 'muted'}">${t.with.online ? 'Online now' : 'Offline'}</div></div>
        <button class="btn ghost sm" id="block">${t.blocked ? 'Unblock' : 'Block'}</button></div>
      <div class="card chat-card" style="margin-top:14px">
        <div class="chat-list dm-list" id="dm-list" aria-live="polite">${listHTML()}</div>
        ${t.canSend ? html`<form class="chat-form" id="dm-form" autocomplete="off">
            <input class="input" name="text" data-keep="dm:${other}" maxlength="400" placeholder="Message ${t.with.username}…" enterkeyhint="send">
            <button class="btn primary" type="submit" aria-label="Send">${ic('send')}</button></form>`
          : html`<p class="small muted center" style="margin-top:10px">${t.reason || "You can't message this player."}</p>`}
        <p class="tiny faint" style="margin-top:10px">${ic('shield')} Never share passwords or pay anyone outside CrestArena. Report problems in Help &amp; complaints.</p>
      </div></div>`);
    scroll();
    const form = view.querySelector('#dm-form');
    if (form) form.onsubmit = async (e) => {
      e.preventDefault();
      const input = form.elements.text; const text = input.value.trim(); if (!text) return;
      const btn = form.querySelector('[type=submit]'); btn.disabled = true;
      try { const { message } = await post('/dm/' + encodeURIComponent(other), { text }); add(message); input.value = ''; input.focus(); }
      catch (err) { toastError(err); } finally { btn.disabled = false; }
    };
    view.querySelector('#block').onclick = async () => {
      const block = !t.blocked;
      if (block && !(await confirmSheet({ title: `Block ${t.with.username}?`, message: "Neither of you can send messages until you unblock. They aren't told.", confirm: 'Block', danger: true }))) return;
      try { await post(`/dm/${encodeURIComponent(other)}/block`, { block }); toast(block ? 'Blocked' : 'Unblocked'); if (await load()) draw(); }
      catch (err) { toastError(err); }
    };
  };
  const add = (m) => {
    if (t.messages.some((x) => x.id === m.id)) return;
    t.messages.push(m);
    const l = view.querySelector('#dm-list');
    if (l) { l.innerHTML = String(listHTML()); scroll(); }
  };
  if (!(await load())) return;
  draw();
  const page = view.querySelector('[data-thread]');
  const onLive = (e) => {
    if (!page.isConnected) return document.removeEventListener('dm', onLive);
    const d = e.detail || {};
    if (d.from === other || d.to === other) {
      add(d.message);
      if (d.from === other) get('/dm/' + encodeURIComponent(other)).then(() => refreshDMUnread()).catch(() => {}); // mark read
    }
  };
  document.addEventListener('dm', onLive);
}
