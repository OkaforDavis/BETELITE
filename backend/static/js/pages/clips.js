// Clips: short gameplay / replay recordings. Upload (up to 60 s, 25 MB),
// an admin approves, players like; the best get small prizes and the most-liked
// clip each week wins a bigger one.
import { get, post, upload, api, API_BASE } from '../api.js';
import { store, gameName } from '../store.js';
import { html, ic, avatar, money, timeAgo, empty, sheet, sheetHead, busy, toast, confirmSheet, skeleton } from '../ui.js';
import { gameChips } from '../components.js';
import { gameIcon, gameArt } from '../gamebrand.js';

const MAX_BYTES = 25 * 1024 * 1024;
const MAX_SECONDS = 60;

export default async function clipsPage(view, { query }) {
  let tab = query.mine ? 'mine' : 'top';
  let game = '';
  let prizes = null;
  const cur = store.get().profile?.currency || 'NGN';

  view.innerHTML = String(html`<div class="page">
    <div class="h1">Clips</div>
    <p class="muted small" style="margin-top:4px" id="clip-intro">Share your best plays and replays. Approved clips go in the feed for everyone to see.</p>
    <button class="btn primary block" id="up" style="margin-top:14px">${ic('upload')} Upload a clip</button>
    <div class="seg" style="margin-top:18px" role="tablist"><button data-t="top">Top this week</button><button data-t="new">New</button><button data-t="mine">My clips</button></div>
    <div id="filters" style="margin-top:12px"></div>
    <div id="feed" style="margin-top:14px">${skeleton(260, 2)}</div></div>`);

  const feed = view.querySelector('#feed');
  view.querySelector('#up').onclick = () => uploadSheet(() => { tab = 'mine'; draw(); });
  view.querySelectorAll('[data-t]').forEach((b) => (b.onclick = () => { tab = b.dataset.t; draw(); }));

  async function draw() {
    view.querySelectorAll('[data-t]').forEach((b) => b.classList.toggle('active', b.dataset.t === tab));
    view.querySelector('#filters').innerHTML = tab === 'mine' ? '' : String(gameChips(game, { all: true }));
    view.querySelectorAll('#filters [data-game]').forEach((b) => (b.onclick = () => { game = b.dataset.game; draw(); }));
    feed.innerHTML = String(skeleton(260, 2));
    try {
      const res = tab === 'mine' ? await get('/clips/mine') : await get(`/clips?sort=${tab}&game=${encodeURIComponent(game)}`);
      if (res.reward && !prizes) {
        prizes = res;
        view.querySelector('#clip-intro').innerHTML = String(html`Share your best plays and replays. Our pick of the best win <b class="brand-text">${money(res.reward[cur] ?? res.reward.NGN, res.reward[cur] ? cur : 'NGN')}</b>, and the most-liked clip each week wins <b class="brand-text">${money(res.weekly[cur] ?? res.weekly.NGN, res.weekly[cur] ? cur : 'NGN')}</b>.`);
      }
      const list = res.clips;
      feed.innerHTML = String(list.length ? html`<div class="clips">${list.map((c) => clipCard(c, tab === 'mine'))}</div>`
        : html`<div class="card flat">${empty('tv', tab === 'mine' ? 'No clips yet' : 'No clips here yet', tab === 'mine' ? 'Upload your best goal, clutch round or comeback.' : 'Be the first: upload a clip.')}</div>`);
      bind(list);
    } catch (e) { feed.innerHTML = String(html`<div class="card flat">${empty('alert', "Couldn't load clips", e.message)}</div>`); }
  }

  function clipCard(c, mine) {
    const uid = store.get().profile.id;
    const pub = c.status === 'approved';
    return html`<article class="clip" data-id="${c.id}">
      <div class="clip-media" data-play="${c.id}" data-pub="${pub ? 1 : ''}">
        ${c.hasPoster ? html`<img src="${pub ? `${API_BASE}/api/public/clips/${c.id}/poster` : ''}" data-poster="${pub ? '' : c.id}" alt="" loading="lazy">` : html`<img class="clip-gameart" src="${gameArt(c.game)}" alt="" loading="lazy">`}
        <span class="clip-play">${ic('chevronRight')}</span><span class="clip-len">0:${String(c.seconds).padStart(2, '0')}</span>
        ${c.featured ? html`<span class="clip-badge">${ic('sparkles')} ${c.weekWin ? 'Clip of the week' : 'Featured'}</span>` : ''}
      </div>
      <div class="clip-body">
        <div class="row" style="gap:10px;min-width:0">${gameIcon(c.game) ? html`<img class="game-ico" src="${gameIcon(c.game)}" alt="">` : ''}
          <div class="grow" style="min-width:0"><div class="h3 ellipsis">${c.title}</div>
            <div class="small muted ellipsis">${c.userId === uid ? 'You' : html`<span data-player="${c.userId}" style="color:var(--text)">${c.username}</span>`} · ${gameName(c.game)} · ${timeAgo(c.createdAt)}</div></div>
          ${pub ? html`<button class="clip-like ${c.liked ? 'on' : ''}" data-like="${c.id}" ${c.userId === uid ? 'disabled' : ''} aria-label="Like">${ic('sparkles')}<span>${c.likes}</span></button>` : ''}</div>
        ${mine ? html`<div class="row between" style="margin-top:10px">
          <span class="badge ${c.status === 'approved' ? 'brand' : c.status === 'rejected' ? 'danger' : 'warn'}">${c.status === 'pending' ? 'Waiting for review' : c.status}</span>
          ${c.rewarded ? html`<span class="small brand-text">${ic('trophy')} Won ${money(c.rewarded, c.currency)}</span>` : ''}
          <button class="link-btn small danger-text" data-del="${c.id}">Delete</button></div>
          ${c.reason ? html`<p class="tiny faint" style="margin-top:6px">Reason: ${c.reason}</p>` : ''}` : ''}
      </div></article>`;
  }

  function bind(list) {
    // Private posters (my pending clips) need the sign-in token.
    feed.querySelectorAll('[data-poster]').forEach(async (img) => {
      const id = img.dataset.poster; if (!id) return;
      const res = await api('GET', `/clips/${id}/poster`, undefined, { raw: true, quiet: true }).catch(() => null);
      if (res?.ok) img.src = URL.createObjectURL(await res.blob());
    });
    feed.querySelectorAll('[data-play]').forEach((m) => (m.onclick = async () => {
      if (m.querySelector('video')) return;
      let src = `${API_BASE}/api/public/clips/${m.dataset.play}/video`;
      if (!m.dataset.pub) {
        m.classList.add('loading');
        const res = await api('GET', `/clips/${m.dataset.play}/video`, undefined, { raw: true }).catch(() => null);
        m.classList.remove('loading');
        if (!res?.ok) return toast("Couldn't load the clip", 'err');
        src = URL.createObjectURL(await res.blob());
      }
      m.innerHTML = `<video src="${src}" controls autoplay playsinline preload="metadata"></video>`;
    }));
    feed.querySelectorAll('[data-like]').forEach((b) => (b.onclick = async () => {
      try { const { liked, likes } = await post(`/clips/${b.dataset.like}/like`); b.classList.toggle('on', liked); b.querySelector('span').textContent = likes; } catch (e) { toast(e.message, 'err'); }
    }));
    feed.querySelectorAll('[data-del]').forEach((b) => (b.onclick = async () => {
      if (await confirmSheet({ title: 'Delete this clip?', message: "It's removed for good.", confirm: 'Delete', danger: true }))
        busy(b, async () => { await api('DELETE', `/clips/${b.dataset.del}`); toast('Clip deleted'); draw(); });
    }));
  }

  await draw();
}

// Read the video's length and grab a frame for the thumbnail (in the browser).
function inspectVideo(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const v = Object.assign(document.createElement('video'), { muted: true, playsInline: true, preload: 'metadata', src: url });
    let done = false;
    const finish = (poster) => { if (done) return; done = true; resolve({ seconds: Math.round(v.duration || 0), poster, url }); };
    v.onloadedmetadata = () => { v.currentTime = Math.min(1, (v.duration || 2) / 2); };
    v.onseeked = () => {
      try {
        const w = Math.min(640, v.videoWidth || 640), h = Math.round(w * ((v.videoHeight || 360) / (v.videoWidth || 640)));
        const c = Object.assign(document.createElement('canvas'), { width: w, height: h });
        c.getContext('2d').drawImage(v, 0, 0, w, h);
        c.toBlob((b) => finish(b), 'image/jpeg', 0.8);
      } catch { finish(null); }
    };
    v.onerror = () => reject(new Error("This video can't be read. Use an MP4 screen recording."));
    setTimeout(() => (v.duration ? finish(null) : null), 6000);
  });
}

function uploadSheet(onDone) {
  let game = store.get().profile.gameProfiles?.[0]?.game || store.get().games[0].id;
  let picked = null;
  sheet(String(html`${sheetHead('Upload a clip', `Up to ${MAX_SECONDS} seconds and 25 MB`)}
    <form id="cu">
      <label class="dropzone" id="cu-drop"><input type="file" accept="video/mp4,video/quicktime,video/webm,video/*" name="video" class="sr-only">
        <span id="cu-inner">${ic('upload')}<b>Choose a screen recording</b><span class="small faint">MP4 or MOV from your phone's screen recorder</span></span></label>
      <div class="field"><span class="label">Game</span><div id="cu-games">${gameChips(game)}</div></div>
      <label class="field"><span class="label">Title</span><input class="input" name="title" required minlength="3" maxlength="80" placeholder="e.g. Last-minute bicycle kick vs Kofi"></label>
      <ul class="checklist" style="margin-top:12px"><li class="ok">${ic('checkCircle')}<span>Your own gameplay or replay from a real match</span></li>
        <li class="ok">${ic('checkCircle')}<span>No swearing, personal details or other people's videos</span></li></ul>
      <div class="sheet-actions"><button class="btn primary block" type="submit" disabled>${ic('upload')} Upload</button></div></form>`), {
    label: 'Upload a clip',
    onMount(root, close) {
      const f = root.querySelector('#cu');
      const submit = f.querySelector('[type=submit]');
      const bindGames = () => root.querySelectorAll('#cu-games [data-game]').forEach((b) => (b.onclick = () => { game = b.dataset.game; root.querySelector('#cu-games').innerHTML = String(gameChips(game)); bindGames(); }));
      bindGames();
      f.video.onchange = async () => {
        const file = f.video.files[0]; if (!file) return;
        picked = null; submit.disabled = true;
        if (file.size > MAX_BYTES) return toast('That video is larger than 25 MB. Trim it first.', 'err');
        try {
          const info = await inspectVideo(file);
          if (info.seconds > MAX_SECONDS + 1) return toast(`That video is ${info.seconds} seconds. Clips can be up to ${MAX_SECONDS}.`, 'err');
          picked = { file, ...info };
          root.querySelector('#cu-inner').innerHTML = `<video src="${info.url}" muted playsinline style="max-height:220px;border-radius:12px"></video><span class="small faint">${info.seconds} s · ${(file.size / 1048576).toFixed(1)} MB · tap to change</span>`;
          submit.disabled = false;
        } catch (e) { toast(e.message, 'err'); }
      };
      f.onsubmit = (e) => {
        e.preventDefault();
        if (!picked) return;
        submit.innerHTML = 'Uploading…';
        busy(submit, async () => {
          const fd = new FormData();
          fd.append('video', picked.file, picked.file.name || 'clip.mp4');
          if (picked.poster) fd.append('poster', picked.poster, 'poster.jpg');
          fd.append('game', game); fd.append('title', f.title.value); fd.append('seconds', String(picked.seconds));
          try { await upload('/clips', fd); } finally { submit.innerHTML = String(html`${ic('upload')} Upload`); }
          close(); toast("Clip uploaded. We'll tell you when it's approved."); onDone();
        });
      };
    },
  });
}
