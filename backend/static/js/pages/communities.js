// Game communities: every game has one. Live chat (with replies), who's online,
// "looking for squad" posts, announcements from moderators, and the game's
// open cups and live streams.
import { get, post, del, quietGet } from '../api.js';
import { store } from '../store.js';
import * as rt from '../realtime.js';
import { html, ic, avatar, timeAgo, timeLeft, toast, toastError, busy, sheet, sheetHead, confirmSheet, empty, skeleton, sectionError } from '../ui.js';
import { GAMES, ORDER, gameIcon, gameArt } from '../gamebrand.js';
import { tournamentCard } from '../components.js';
import { navigate } from '../router.js';

const TABS = [['chat', 'chat', 'Chat'], ['squads', 'users', 'Squads'], ['online', 'radio', 'Online'], ['events', 'trophy', 'Events']];
const drafts = new Map(); // game → unsent text

const sortCommunities = (list) => [...list].sort((a, b) => (b.joined - a.joined) || (b.online - a.online) || (ORDER.indexOf(a.game) - ORDER.indexOf(b.game)));
const short = (n) => (n >= 10000 ? Math.round(n / 1000) + 'k' : n >= 1000 ? (n / 1000).toFixed(1).replace('.0', '') + 'k' : String(n));
const countLine = (c) => `${short(c.online)} online · ${short(c.members)} ${c.members === 1 ? 'member' : 'members'}`;

function communityCard(c) {
  const g = GAMES[c.game] || {};
  return html`<a class="comm-card" href="/communities/${c.game}" style="--gc:${g.color || 'var(--brand)'}">
    <div class="row" style="gap:10px"><img class="comm-icon" src="${gameIcon(c.game)}" alt="" width="40" height="40" loading="lazy">
      <div style="min-width:0"><div class="h3 ellipsis">${c.short}</div>
        <div class="tiny ${c.online ? 'brand-text' : 'faint'} row" style="gap:5px"><span class="live-dot ${c.online ? 'on' : ''}"></span>${countLine(c)}</div></div></div>
    <div class="small muted comm-last">${c.last ? html`<b>${c.last.username}:</b> ${c.last.body}` : 'No messages yet. Start the chat!'}</div>
    ${c.joined ? html`<span class="badge brand">${ic('check')} Joined</span>` : html`<span class="badge">${ic('plus')} Join</span>`}
  </a>`;
}

// Home: a strip of game communities (joined first, then the busiest).
export async function communityStrip(el) {
  if (!el) return;
  const load = async () => {
    try {
      const { communities } = await quietGet('/communities');
      if (!el.isConnected) return;
      el.innerHTML = String(html`<div class="comm-strip">${sortCommunities(communities).map(communityCard)}</div>`);
    } catch (e) { if (el.isConnected) sectionError(el, e.message, load); }
  };
  await load();
}

export default async function communities(view, params) {
  if (params.game) return communityPage(view, params.game, params.query?.tab);
  const draw = async () => {
    const { communities } = await get('/communities');
    view.innerHTML = String(html`<div class="page">
      <div class="eyebrow">${ic('users')} Communities</div>
      <h1 class="h1" style="margin-top:6px">Find your people</h1>
      <p class="muted" style="margin-top:6px">Join your game's community to chat live, find squad mates, see who's online and never miss a cup.</p>
      <div class="comm-grid" style="margin-top:18px">${sortCommunities(communities).map(communityCard)}</div>
      <p class="tiny faint center" style="margin-top:24px">Game names and images belong to their publishers. CrestArena is not affiliated with them.</p>
    </div>`);
  };
  await draw();
  const t = setInterval(() => document.visibilityState === 'visible' && view.querySelector('.comm-grid') && draw().catch(() => {}), 45000);
  return () => clearInterval(t);
}

// ── One community ─────────────────────────────────────────────────────

async function communityPage(view, game, startTab) {
  const g = GAMES[game];
  if (!g) return navigate('/communities', { replace: true });
  const me = store.get().profile?.id;
  let c = (await get(`/communities/${game}`)).community;
  let tab = TABS.some((x) => x[0] === startTab) ? startTab : 'chat';
  let replyTo = null; // message being replied to
  let posts = null;
  let online = null;

  const shell = () => {
    view.innerHTML = String(html`<div class="page community" style="--gc:${g.color}">
      <a class="small muted row" href="/communities" style="gap:4px">${ic('chevronLeft')} All communities</a>
      <header class="comm-hero" style="margin-top:10px">
        <img class="comm-hero-art" src="${gameArt(game)}" alt="" decoding="async"><div class="comm-hero-shade"></div>
        <div class="comm-hero-body">
          <img class="comm-icon lg" src="${gameIcon(game)}" alt="" width="56" height="56">
          <div class="grow" style="min-width:0"><div class="tiny" style="opacity:.8;letter-spacing:.08em;text-transform:uppercase">Community</div><h1 class="h2 ellipsis">${g.short}</h1>
            <div class="small row" style="gap:6px;white-space:nowrap" id="comm-count"><span class="live-dot ${c.online ? 'on' : ''}"></span>${countLine(c)}</div></div>
          <div id="comm-join">${joinBtn()}</div>
        </div>
      </header>
      <div id="pinned">${pinnedHTML()}</div>
      <div class="seg comm-tabs" role="tablist" style="margin-top:16px">${TABS.map(([id, i, label]) => html`<button type="button" role="tab" data-tab="${id}" class="${tab === id ? 'active' : ''}" aria-selected="${tab === id}">${ic(i)}<span>${label}</span></button>`)}</div>
      <div id="tab-body" style="margin-top:14px"></div>
      <p class="tiny faint" style="margin-top:14px">${ic('shield')} Be respectful. No links, scams or selling accounts. Never share passwords or pay anyone outside CrestArena. Swipe a message left to reply, or tap it for more.</p>
    </div>`);
    view.querySelectorAll('[data-tab]').forEach((b) => (b.onclick = () => { tab = b.dataset.tab; history.replaceState({}, '', `/communities/${game}${tab === 'chat' ? '' : '?tab=' + tab}`); shell(); }));
    bindJoin();
    bindPinned();
    drawTab();
  };

  const joinBtn = () => (c.joined
    ? html`<button class="btn ghost sm" type="button" data-leave aria-label="Community options">${ic('check')} Joined${c.role === 'mod' ? ' · Mod' : ''}</button>`
    : html`<button class="btn primary sm" type="button" data-join>${ic('plus')} Join</button>`);
  const bindJoin = () => {
    const box = view.querySelector('#comm-join');
    box.querySelector('[data-join]')?.addEventListener('click', (e) => joinNow(e.currentTarget));
    box.querySelector('[data-leave]')?.addEventListener('click', async () => {
      if (!(await confirmSheet({ title: `Leave the ${g.short} community?`, message: "You can still read it, but you won't be able to chat or join squads. You can join again any time.", confirm: 'Leave', danger: true }))) return;
      try { await post(`/communities/${game}/join`, { join: false }); await reload(); toast('You left the community', 'info'); } catch (e) { toastError(e); }
    });
  };
  const joinNow = (btn) => busy(btn, async () => { await post(`/communities/${game}/join`); await reload(); toast(`Welcome to the ${g.short} community!`); });
  const reload = async () => { c = (await get(`/communities/${game}`)).community; shell(); };

  const pinnedHTML = () => (c.pinned.length ? html`<div class="stack" style="margin-top:14px">${c.pinned.map((p) => html`<div class="card comm-pin">
      <div class="row between" style="gap:8px"><div class="tiny brand-text row" style="gap:5px">${ic('bellRing')} Announcement · ${p.username} · ${timeAgo(p.createdAt)}</div>
        ${c.canModerate ? html`<button class="icon-btn sm" type="button" data-unpin="${p.id}" aria-label="Remove announcement">${ic('x')}</button>` : ''}</div>
      <div style="margin-top:6px;white-space:pre-wrap">${p.body}</div></div>`)}</div>` : '');
  const bindPinned = () => view.querySelectorAll('[data-unpin]').forEach((b) => (b.onclick = async () => {
    if (!(await confirmSheet({ title: 'Remove this announcement?', confirm: 'Remove', danger: true }))) return;
    try { await del(`/communities/${game}/posts/${b.dataset.unpin}`); await reload(); } catch (e) { toastError(e); }
  }));

  const body = () => view.querySelector('#tab-body');
  const drawTab = () => {
    const el = body(); if (!el) return;
    if (tab === 'chat') return drawChat(el);
    if (tab === 'squads') return drawSquads(el);
    if (tab === 'online') return drawOnline(el);
    return drawEvents(el);
  };

  // ── Chat ──
  const msgHTML = (m) => html`<div class="msg comm-msg ${m.userId === me ? 'me' : ''}" data-msg="${m.id}" tabindex="0" role="button" aria-label="Message from ${m.username}. Tap for options, swipe left to reply">
    ${m.userId === me ? '' : html`<div class="row" style="gap:6px"><span data-player="${m.userId}">${avatar(m.username, m.avatarUrl, 'xs')}</span>
      <span class="tiny brand-text" data-player="${m.userId}">${m.username}</span>${m.mod ? html`<span class="badge brand tiny-badge">Mod</span>` : ''}</div>`}
    ${m.reply ? html`<div class="comm-quote"><b>${m.reply.username}</b> ${m.reply.body}</div>` : ''}
    <div class="bubble">${m.body}</div><div class="tiny faint">${timeAgo(m.createdAt)}</div></div>`;
  const listHTML = () => (c.messages.length ? html`${c.messages.map(msgHTML)}`
    : html`<p class="small muted center" style="padding:24px 8px">No messages yet. Say hi to the ${g.short} community!</p>`);
  const scrollDown = () => { const l = view.querySelector('#comm-list'); if (l) l.scrollTop = l.scrollHeight; };
  const nearBottom = () => { const l = view.querySelector('#comm-list'); return !l || l.scrollHeight - l.scrollTop - l.clientHeight < 120; };
  const redrawList = (stick = true) => {
    const l = view.querySelector('#comm-list'); if (!l) return;
    l.innerHTML = String(listHTML());
    if (stick) scrollDown();
  };
  const replyBar = () => (replyTo ? html`<div class="comm-replying"><div class="grow ellipsis small">${ic('chat')} Replying to <b>${replyTo.username}</b>: ${replyTo.body}</div>
      <button class="icon-btn sm" type="button" data-noreply aria-label="Cancel reply">${ic('x')}</button></div>` : '');

  const drawChat = (el) => {
    const muted = c.mutedUntil ? new Date(c.mutedUntil) : null;
    el.innerHTML = String(html`<div class="card chat-card">
      <div class="chat-list comm-list" id="comm-list" aria-live="polite">${listHTML()}</div>
      ${!c.joined ? html`<button class="btn primary block" type="button" data-join2 style="margin-top:12px">${ic('plus')} Join to chat</button>`
      : muted ? html`<p class="small warn-text center" style="margin-top:12px">${ic('lock')} A moderator muted you here until ${muted.toLocaleString([], { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}. You can still read the chat.</p>`
      : html`<div id="reply-slot">${replyBar()}</div><form class="chat-form" id="comm-form" autocomplete="off">
          <input class="input" name="text" data-keep="community:${game}" maxlength="400" placeholder="Message the ${g.short} community…" value="${drafts.get(game) || ''}" enterkeyhint="send">
          <button class="btn primary" type="submit" aria-label="Send">${ic('send')}</button></form>`}
    </div>`);
    scrollDown();
    el.querySelector('[data-join2]')?.addEventListener('click', (e) => joinNow(e.currentTarget));
    const form = el.querySelector('#comm-form');
    if (form) {
      const input = form.elements.text;
      input.addEventListener('input', () => drafts.set(game, input.value));
      form.onsubmit = async (e) => {
        e.preventDefault();
        const text = input.value.trim(); if (!text) return;
        const btn = form.querySelector('[type=submit]'); btn.disabled = true;
        try {
          const { message } = await post(`/communities/${game}/messages`, { text, replyTo: replyTo?.id || '' });
          addMessage(message, true);
          input.value = ''; drafts.delete(game); setReply(null); input.focus();
        } catch (err) { toastError(err); } finally { btn.disabled = false; }
      };
    }
    bindReplyBar();
    bindSwipe(el.querySelector('#comm-list'));
    el.querySelector('#comm-list').addEventListener('click', (e) => {
      if (swallowClick) return; // the end of a swipe, not a tap
      if (e.target.closest('[data-player]')) return; // name/photo opens the profile
      const row = e.target.closest('[data-msg]');
      const m = row && c.messages.find((x) => x.id === row.dataset.msg);
      if (m) messageActions(m);
    });
    el.querySelector('#comm-list').addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      const m = c.messages.find((x) => x.id === e.target.closest?.('[data-msg]')?.dataset.msg);
      if (m) messageActions(m);
    });
  };
  // Swipe a message to the left to reply (like Telegram). A tap still opens
  // the options menu. Up/down drags scroll the chat as usual.
  let swallowClick = false;
  const bindSwipe = (list) => {
    let s = null;
    list.addEventListener('pointerdown', (e) => {
      if (!c.joined || c.mutedUntil || e.button > 0) return;
      const row = e.target.closest('[data-msg]');
      if (row) s = { row, x: e.clientX, y: e.clientY, dx: 0, on: false, id: e.pointerId };
    });
    list.addEventListener('pointermove', (e) => {
      if (!s || e.pointerId !== s.id) return;
      const dx = e.clientX - s.x, dy = e.clientY - s.y;
      if (!s.on) {
        if (Math.abs(dy) > 10 && Math.abs(dy) > Math.abs(dx)) { s = null; return; } // scrolling
        if (dx > -12) return; // only leftwards
        s.on = true; s.row.classList.add('swiping');
        try { s.row.setPointerCapture(e.pointerId); } catch { /* old browser */ }
      }
      s.dx = Math.max(-90, Math.min(0, dx));
      s.row.style.transform = `translateX(${s.dx}px)`;
      const ready = s.dx <= -60;
      if (ready && !s.row.classList.contains('swipe-ready')) (window.CrestNative?.haptic ? window.CrestNative.haptic() : navigator.vibrate?.(12));
      s.row.classList.toggle('swipe-ready', ready);
    });
    const end = () => {
      if (!s) return;
      const t = s; s = null;
      if (!t.on) return;
      swallowClick = true; setTimeout(() => (swallowClick = false), 350);
      t.row.classList.remove('swiping', 'swipe-ready'); t.row.style.transform = '';
      if (t.dx <= -60) { const m = c.messages.find((x) => x.id === t.row.dataset.msg); if (m) setReply(m); }
    };
    list.addEventListener('pointerup', end);
    list.addEventListener('pointercancel', end);
  };
  const bindReplyBar = () => view.querySelector('[data-noreply]')?.addEventListener('click', () => setReply(null));
  const setReply = (m) => {
    replyTo = m;
    const slot = view.querySelector('#reply-slot'); if (!slot) return;
    slot.innerHTML = String(replyBar()); bindReplyBar();
    if (m) view.querySelector('#comm-form input')?.focus();
  };
  const addMessage = (m, mine = false) => {
    if (c.messages.some((x) => x.id === m.id)) return;
    const stick = mine || nearBottom();
    c.messages.push(m);
    if (c.messages.length > 200) c.messages.splice(0, c.messages.length - 200);
    redrawList(stick);
  };

  const messageActions = (m) => {
    const mine = m.userId === me;
    const opts = [];
    if (c.joined && !c.mutedUntil) opts.push(['reply', 'chat', 'Reply']);
    if (!mine) opts.push(['profile', 'user', `View ${m.username}'s profile`], ['dm', 'send', `Message ${m.username}`]);
    if (!mine) opts.push(['report', 'flag', 'Report message']);
    if (mine || c.canModerate) opts.push(['delete', 'trash', 'Delete message']);
    if (!mine && c.canModerate) opts.push(['mute', 'lock', `Mute ${m.username}`]);
    if (!mine && c.canAssign) opts.push(['mod', 'shield', `Make ${m.username} a moderator`]);
    if (!opts.length) return;
    sheet(String(html`${sheetHead(m.username, m.body.length > 90 ? m.body.slice(0, 90) + '…' : m.body)}
      <div class="list">${opts.map(([a, i, t]) => html`<button class="list-row" type="button" data-a="${a}"><div class="icon-tile ${a === 'delete' || a === 'report' || a === 'mute' ? 'danger' : 'brand'}">${ic(i)}</div><div class="grow h3">${t}</div></button>`)}</div>`), {
      label: 'Message options',
      onMount: (root, close) => root.querySelectorAll('[data-a]').forEach((b) => (b.onclick = async () => {
        close();
        const a = b.dataset.a;
        if (a === 'reply') setReply(m);
        else if (a === 'profile') navigate('/players/' + m.userId);
        else if (a === 'dm') navigate('/messages/' + m.userId);
        else if (a === 'report') reportSheet(m);
        else if (a === 'delete') {
          if (!(await confirmSheet({ title: 'Delete this message?', message: mine ? '' : `It's removed for everyone. ${m.username} isn't told.`, confirm: 'Delete', danger: true }))) return;
          try { await del(`/communities/${game}/messages/${m.id}`); removeMessage(m.id); } catch (e) { toastError(e); }
        } else if (a === 'mute') muteSheet(m.userId, m.username);
        else if (a === 'mod') setMod(m.userId, m.username, true);
      })),
    });
  };
  const removeMessage = (id) => {
    const i = c.messages.findIndex((x) => x.id === id);
    if (i < 0) return;
    c.messages.splice(i, 1);
    c.messages.forEach((x) => { if (x.reply?.id === id) x.reply.body = 'Message removed'; });
    if (replyTo?.id === id) setReply(null);
    redrawList(false);
  };

  const reportSheet = (m) => {
    const reasons = ['Insults or bullying', 'Scam or selling accounts', 'Spam', 'Hate or threats', 'Something else'];
    sheet(String(html`${sheetHead('Report message', 'Admins check every report. Messages reported by several players are hidden right away.')}
      <div class="list">${reasons.map((r) => html`<button class="list-row" type="button" data-r="${r}"><div class="grow h3">${r}</div>${ic('chevronRight', 'chev')}</button>`)}</div>`), {
      label: 'Report message',
      onMount: (root, close) => root.querySelectorAll('[data-r]').forEach((b) => (b.onclick = async () => {
        close();
        try { await post(`/communities/${game}/messages/${m.id}/report`, { reason: b.dataset.r }); toast('Thanks, we got your report'); } catch (e) { toastError(e); }
      })),
    });
  };
  const muteSheet = (userId, name) => {
    const opts = [[1, '1 hour'], [24, '1 day'], [24 * 7, '7 days'], [0, 'Unmute']];
    sheet(String(html`${sheetHead(`Mute ${name}`, 'They can still read the chat, but not post here.')}
      <div class="list">${opts.map(([h, t]) => html`<button class="list-row" type="button" data-h="${h}"><div class="grow h3">${t}</div></button>`)}</div>`), {
      label: 'Mute player',
      onMount: (root, close) => root.querySelectorAll('[data-h]').forEach((b) => (b.onclick = async () => {
        close();
        try { await post(`/communities/${game}/mute`, { userId, hours: Number(b.dataset.h) }); toast(Number(b.dataset.h) ? `${name} is muted here` : `${name} can chat again`); } catch (e) { toastError(e); }
      })),
    });
  };
  const setMod = async (userId, name, on) => {
    if (!(await confirmSheet({ title: on ? `Make ${name} a moderator?` : `Remove ${name} as moderator?`,
      message: on ? `${name} will be able to delete messages, mute players and post announcements in the ${g.short} community.` : '', confirm: on ? 'Make moderator' : 'Remove', danger: !on }))) return;
    try { await post(`/communities/${game}/mods`, { userId, on }); toast(on ? `${name} is now a moderator` : `${name} is no longer a moderator`); online = null; if (tab === 'online') drawTab(); } catch (e) { toastError(e); }
  };

  // ── Squads ──
  const postCard = (p) => {
    const mine = p.userId === me;
    const inIt = p.joined.some((j) => j.userId === me);
    const left = Math.max(0, p.slots - p.joined.length);
    return html`<div class="card comm-squad ${p.closed ? 'full' : ''}">
      <div class="row" style="gap:10px"><span data-player="${p.userId}">${avatar(p.username, p.avatarUrl, 'sm')}</span>
        <div class="grow" style="min-width:0"><div class="h3 ellipsis" data-player="${p.userId}">${mine ? 'You' : p.username}</div>
          <div class="tiny faint">${timeAgo(p.createdAt)}${p.expiresAt && !p.closed ? ' · ends in ' + timeLeft(p.expiresAt) : ''}</div></div>
        <span class="badge ${p.closed ? '' : 'brand'}">${p.closed ? 'Full' : `Needs ${left}`}</span></div>
      <div style="margin-top:10px;white-space:pre-wrap">${p.body}</div>
      ${p.mode || p.rank ? html`<div class="chips" style="margin-top:8px">${p.mode ? html`<span class="chip static">${ic('gamepad')} ${p.mode}</span>` : ''}${p.rank ? html`<span class="chip static">${ic('star')} ${p.rank}</span>` : ''}</div>` : ''}
      ${p.joined.length ? html`<div class="member-strip">${p.joined.map((j) => html`<a class="member" href="/players/${j.userId}"><span class="av-dot ${j.online ? 'on' : ''}">${avatar(j.username, j.avatarUrl, 'sm')}</span><span class="tiny ellipsis">${j.userId === me ? 'You' : j.username}</span></a>`)}</div>` : ''}
      <div class="row" style="gap:8px;margin-top:12px;flex-wrap:wrap">
        ${mine ? '' : inIt ? html`<button class="btn ghost sm" type="button" data-out="${p.id}">${ic('x')} I'm out</button>`
          : p.closed ? '' : html`<button class="btn primary sm" type="button" data-in="${p.id}">${ic('check')} I'm in</button>`}
        ${mine ? '' : html`<a class="btn ghost sm" href="/messages/${p.userId}">${ic('chat')} Message</a>`}
        ${mine || c.canModerate ? html`<button class="btn ghost sm" type="button" data-close-post="${p.id}">${ic('trash')} ${mine ? 'Close' : 'Remove'}</button>` : ''}
      </div></div>`;
  };
  const drawSquads = async (el) => {
    if (!posts) el.innerHTML = String(skeleton(160, 2));
    else paintSquads(el);
    try { posts = (await get(`/communities/${game}/posts`)).posts; if (tab === 'squads' && el.isConnected) paintSquads(el); }
    catch (e) { if (el.isConnected) sectionError(el, e.message, () => drawSquads(el)); }
  };
  const paintSquads = (el) => {
    el.innerHTML = String(html`<button class="btn primary block" type="button" data-newpost>${ic('users')} Looking for players? Post it</button>
      <div class="stack" style="margin-top:14px">${posts.length ? posts.map(postCard)
        : html`<div class="card flat">${empty('users', 'No squad posts right now', `Post what you need, like "Need 2 for ranked, Heroic+". Posts close after 6 hours.`)}</div>`}</div>`);
    el.querySelector('[data-newpost]').onclick = () => (c.joined ? newPostSheet() : toast('Join the community first', 'info'));
    el.querySelectorAll('[data-in]').forEach((b) => (b.onclick = () => (c.joined ? busy(b, async () => {
      const { full } = await post(`/communities/${game}/posts/${b.dataset.in}/join`);
      toast(full ? "You're in, and the squad is full! Message them to team up." : "You're in! Message them to team up.");
      await drawSquads(el);
    }) : toast('Join the community first', 'info'))));
    el.querySelectorAll('[data-out]').forEach((b) => (b.onclick = () => busy(b, async () => { await post(`/communities/${game}/posts/${b.dataset.out}/join`, { in: false }); await drawSquads(el); })));
    el.querySelectorAll('[data-close-post]').forEach((b) => (b.onclick = async () => {
      if (!(await confirmSheet({ title: 'Remove this squad post?', confirm: 'Remove', danger: true }))) return;
      try { await del(`/communities/${game}/posts/${b.dataset.closePost}`); await drawSquads(el); } catch (e) { toastError(e); }
    }));
  };
  const newPostSheet = (kind = 'squad') => {
    const squad = kind === 'squad';
    sheet(String(html`${sheetHead(squad ? 'Find squad mates' : 'Post an announcement', squad ? 'Your post stays up for 6 hours or until your squad is full.' : 'Shown at the top of the community.')}
      <form class="stack" id="post-form" style="margin-top:12px">
        ${squad ? html`<label class="field"><span class="label">Players needed</span>
          <select class="input" name="slots">${[1, 2, 3, 4, 5, 6, 7, 8, 9].map((n) => html`<option value="${n}" ${n === 2 ? 'selected' : ''}>${n}</option>`)}</select></label>
          <label class="field"><span class="label">Game mode (optional)</span><input class="input" name="mode" maxlength="40" placeholder="${g.modes?.[1] || 'Ranked'}"></label>
          <label class="field"><span class="label">Rank (optional)</span><input class="input" name="rank" maxlength="30" placeholder="e.g. Diamond, Heroic, Legend"></label>` : ''}
        <label class="field"><span class="label">${squad ? 'Message' : 'Announcement'}</span>
          <textarea class="input" name="body" rows="3" maxlength="400" required placeholder="${squad ? 'Need 2 for ranked tonight at 8pm. Mic on, no quitters.' : 'Weekly cup on Friday at 8pm. Register on the Compete tab.'}"></textarea></label>
        <button class="btn primary block" type="submit">${ic('send')} Post</button>
      </form>`), {
      label: squad ? 'New squad post' : 'New announcement',
      onMount: (root, close) => {
        const f = root.querySelector('#post-form');
        f.onsubmit = (e) => {
          e.preventDefault();
          busy(f.querySelector('[type=submit]'), async () => {
            await post(`/communities/${game}/posts`, { kind, body: f.elements.body.value, mode: f.elements.mode?.value || '', rank: f.elements.rank?.value || '', slots: Number(f.elements.slots?.value || 0) });
            close();
            toast(squad ? 'Posted! You get a notification when someone joins.' : 'Announcement posted');
            if (squad) { posts = null; tab = 'squads'; shell(); } else await reload();
          });
        };
      },
    });
  };

  // ── Online ──
  const drawOnline = async (el) => {
    if (!online) el.innerHTML = String(skeleton(56, 4));
    try {
      online = (await get(`/communities/${game}/online`)).online;
      if (tab !== 'online' || !el.isConnected) return;
      el.innerHTML = String(html`${c.canModerate ? html`<button class="btn ghost block" type="button" data-announce style="margin-bottom:12px">${ic('bellRing')} Post an announcement</button>` : ''}
        ${online.length ? html`<div class="list">${online.map((m) => html`<div class="list-row">
          <a href="/players/${m.userId}" class="av-dot on">${avatar(m.username, m.avatarUrl, 'sm')}</a>
          <a class="grow" href="/players/${m.userId}" style="color:inherit;min-width:0"><div class="h3 ellipsis">${m.userId === me ? 'You' : m.username}</div>
            <div class="tiny brand-text">${m.mod ? 'Moderator · ' : ''}Online now</div></a>
          ${m.userId === me ? '' : html`<a class="btn ghost sm" href="/messages/${m.userId}" aria-label="Message ${m.username}">${ic('chat')}</a>`}
          ${m.userId !== me && (c.canModerate || c.canAssign) ? html`<button class="icon-btn sm" type="button" data-member="${m.userId}" aria-label="Moderate ${m.username}">${ic('shield')}</button>` : ''}
        </div>`)}</div>`
        : html`<div class="card flat">${empty('radio', 'Nobody else is online here', `Members show up here when they have CrestArena open. Invite your friends who play ${g.short}!`)}</div>`}`);
      el.querySelector('[data-announce]')?.addEventListener('click', () => newPostSheet('announce'));
      el.querySelectorAll('[data-member]').forEach((b) => (b.onclick = () => memberActions(online.find((m) => m.userId === b.dataset.member))));
    } catch (e) { if (el.isConnected) sectionError(el, e.message, () => drawOnline(el)); }
  };
  const memberActions = (m) => {
    if (!m) return;
    const opts = [];
    if (c.canModerate) opts.push(['mute', 'lock', `Mute or unmute ${m.username}`]);
    if (c.canAssign) opts.push(m.mod ? ['unmod', 'x', 'Remove as moderator'] : ['mod', 'shield', 'Make moderator']);
    sheet(String(html`${sheetHead(m.username)}<div class="list">${opts.map(([a, i, t]) => html`<button class="list-row" type="button" data-a="${a}"><div class="icon-tile brand">${ic(i)}</div><div class="grow h3">${t}</div></button>`)}</div>`), {
      label: 'Member options',
      onMount: (root, close) => root.querySelectorAll('[data-a]').forEach((b) => (b.onclick = () => {
        close();
        if (b.dataset.a === 'mute') muteSheet(m.userId, m.username);
        else setMod(m.userId, m.username, b.dataset.a === 'mod');
      })),
    });
  };

  // ── Events: this game's cups and live streams ──
  const drawEvents = async (el) => {
    el.innerHTML = String(skeleton(140, 2));
    try {
      const [{ tournaments }, { streams }] = await Promise.all([get('/tournaments'), get('/streams')]);
      if (tab !== 'events' || !el.isConnected) return;
      const cups = tournaments.filter((t) => t.game === game && ['open', 'live', 'active', 'running'].includes(t.status)).slice(0, 8);
      const live = streams.filter((s) => s.game === game);
      el.innerHTML = String(html`<h2 class="h3">${ic('radio')} Live now</h2>
        ${live.length ? html`<div class="list" style="margin-top:8px">${live.map((s) => html`<a class="list-row" href="/watch/${s.id}"><div class="icon-tile danger">${ic('radio')}</div>
          <div class="grow" style="min-width:0"><div class="h3 ellipsis">${s.title || s.hostName + ' is live'}</div><div class="small muted">${s.hostName}</div></div>${ic('chevronRight', 'chev')}</a>`)}</div>`
        : html`<p class="small muted" style="margin-top:6px">No ${g.short} streams right now.</p>`}
        <h2 class="h3" style="margin-top:18px">${ic('trophy')} ${g.short} cups</h2>
        ${cups.length ? html`<div class="stack" style="margin-top:8px">${cups.map(tournamentCard)}</div>`
        : html`<div class="card flat" style="margin-top:8px">${empty('trophy', `No ${g.short} cups open`, 'New cups are posted every week. Moderators announce them here too.')}</div>`}`);
    } catch (e) { if (el.isConnected) sectionError(el, e.message, () => drawEvents(el)); }
  };

  // ── Live updates ──
  const room = 'community_' + game;
  rt.joinRoom(room);
  const offs = [
    rt.on('community_msg', (d) => { if (d?.game === game && d.message) { if (tab === 'chat') addMessage(d.message, d.message.userId === me); else if (!c.messages.some((x) => x.id === d.message.id)) c.messages.push(d.message); } }),
    rt.on('community_del', (d) => { if (d?.game === game) removeMessage(d.id); }),
    rt.on('community_post', (d) => {
      if (d?.game !== game) return;
      if (d.kind === 'announce') reload().catch(() => {});
      else { posts = null; if (tab === 'squads') drawSquads(body()); }
    }),
  ];
  // Counts and "online" drift; refresh them quietly.
  const timer = setInterval(async () => {
    if (document.visibilityState !== 'visible') return;
    const fresh = await quietGet(`/communities/${game}`).catch(() => null);
    if (!fresh?.community) return;
    const n = fresh.community;
    Object.assign(c, { members: n.members, online: n.online, mutedUntil: n.mutedUntil, canModerate: n.canModerate, role: n.role });
    const cnt = view.querySelector('#comm-count');
    if (cnt) cnt.innerHTML = String(html`<span class="live-dot ${c.online ? 'on' : ''}"></span>${countLine(c)}`);
    // Catch up on anything missed while the connection was down.
    n.messages.forEach((m) => { if (!c.messages.some((x) => x.id === m.id)) addMessage(m); });
    if (tab === 'online') drawOnline(body());
  }, 30000);

  shell();
  return () => { offs.forEach((off) => off()); rt.leaveRoom(room); clearInterval(timer); };
}
