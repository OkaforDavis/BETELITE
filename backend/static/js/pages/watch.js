import { get, post, del } from '../api.js';
import { store, gameName } from '../store.js';
import { html, ic, timeAgo, empty, skeleton, sheet, sheetHead, busy, toast, toastError, esc, confirmSheet } from '../ui.js';
import { sk } from '../skeletons.js';
import { gameChips } from '../components.js';
import { navigate } from '../router.js';
import * as rt from '../realtime.js';
import { tipButton, bindTipButtons } from '../tips.js';
import { inApp, isAndroid, appLiveStream, appCanStreamScreen, appCanFaceCam, appStartScreenStream, appStopScreenStream, appSetStreamCamera, appCanOpenDnd, appOpenDnd, appBatteryOk, appRequestBattery, appStreamHealth, appSetLandscape } from '../native.js';

// Served from crestarena.com (cached for a year) instead of a CDN that
// looked up the newest version on every visit.
const LIVEKIT_SRC = '/vendor/livekit-client-2.26.3.js';
const browserScreen = !!navigator.mediaDevices?.getDisplayMedia && !/android|iphone|ipad/i.test(navigator.userAgent);
const appScreen = appCanStreamScreen(); // the Android app streams the screen itself
const canShareScreen = browserScreen || appScreen;
const canBoth = browserScreen || appCanFaceCam(); // screen + face camera bubble
const SRC_HINT = {
  camera: '',
  screen: appScreen ? 'After you tap Start, Android asks to record your <b>entire screen</b>. Tap <b>Start now</b>, then open your game. It keeps streaming until you tap <b>Stop</b>. Tip: turn on Do Not Disturb so message pop-ups from other apps don’t show on stream.' : '',
  both: appScreen ? 'Your game full screen, with your face in a small bubble. Allow the camera and screen recording, then open your game. Tip: turn on Do Not Disturb so message pop-ups don’t show on stream.' : 'Your screen, with your face in a small bubble in the corner.',
};
const screenHint = () => canShareScreen ? '' : inApp
  ? 'Update the CrestArena app to stream your screen. Until then, use your camera.'
  : isAndroid ? "Phone browsers can't share the screen. Get the CrestArena app to stream your screen, or use your camera."
  : "Phone browsers can't share the screen. Use your camera, or go live from a computer to share your screen.";

export default async function watch(view, { id }) {
  return id ? room(view, id) : list(view);
}

async function list(view) {
  view.innerHTML = String(html`<div class="page">
    <div class="row between"><div><div class="h1">Live</div><div class="muted small" style="margin-top:4px">Watch players compete in real time.</div></div>
      <button class="btn primary sm" id="golive">${ic('radio')} Go live</button></div>
    <div id="streams" style="margin-top:18px">${sk.rows(3)}</div></div>`);
  view.querySelector('#golive').onclick = goLive;

  const draw = async () => {
    const { streams } = await get('/streams');
    const el = view.querySelector('#streams');
    if (!el) return;
    el.innerHTML = String(streams.length ? html`<div class="stack">${streams.map((s) => html`
      <a class="card tap row" href="/watch/${s.id}" style="color:inherit">
        <div class="icon-tile danger">${ic('radio')}</div>
        <div class="grow"><div class="h3 ellipsis">${s.title}</div><div class="small muted ellipsis">${s.hostName}${s.game ? ' · ' + gameName(s.game) : ''} · started ${timeAgo(s.startedAt)}</div></div>
        <span class="badge danger live">Live</span></a>`)}</div>`
      : html`<div class="card flat">${empty('tv', 'Nobody is live right now', 'Start a stream and your match will show up here for others to watch.')}</div>`);
  };
  await draw();
  const offs = [rt.on('stream_start', draw), rt.on('stream_end', draw)];
  return () => offs.forEach((f) => f());
}

const isMember = () => { const p = store.get().profile; return p.isAdmin || (p.tier && p.tier !== 'free'); };

async function goLive() {
  if (!isMember()) {
    if (await confirmSheet({ title: 'Go live with a plan', message: 'Streaming your matches is a membership perk. Any plan (from Pro) lets you go live and chat in streams.', confirm: 'See plans' })) navigate('/membership');
    return;
  }
  let game = store.get().profile.gameProfiles[0]?.game || '';
  sheet(String(html`${sheetHead('Go live', 'Stream your match to the CrestArena community')}
    <form id="gl"><label class="field"><span class="label">Title</span><input class="input" name="title" maxlength="60" placeholder="e.g. Weekend Cup semi-final" required></label>
      <div class="field"><span class="label">Game</span><div id="g">${gameChips(game)}</div></div>
      <div class="field"><span class="label">Source</span><div class="seg" id="src">
        <button type="button" data-src="camera" class="active">${ic('camera')} Camera</button>
        <button type="button" data-src="screen" ${canShareScreen ? '' : 'disabled'}>${ic('monitor')} Screen</button>
        <button type="button" data-src="both" ${canBoth ? '' : 'disabled'}>${ic('users')} Both</button></div>
        ${canShareScreen ? '' : html`<p class="hint">${screenHint()}</p>`}
        <p class="hint" id="src-hint" hidden></p></div>
      <div class="sheet-actions"><button class="btn primary block" type="submit">${ic('radio')} Start streaming</button></div></form>`), {
    label: 'Go live',
    onMount(root, close) {
      let source = 'camera';
      const bindG = () => root.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => { game = b.dataset.game; root.querySelector('#g').innerHTML = String(gameChips(game)); bindG(); }));
      bindG();
      root.querySelectorAll('[data-src]').forEach((b) => (b.onclick = () => {
        source = b.dataset.src;
        root.querySelectorAll('[data-src]').forEach((x) => x.classList.toggle('active', x === b));
        const h = root.querySelector('#src-hint'); h.innerHTML = SRC_HINT[source] || ''; h.hidden = !h.innerHTML;
      }));
      root.querySelector('#gl').onsubmit = (e) => {
        e.preventDefault();
        busy(e.target.querySelector('[type=submit]'), async () => {
          const { stream } = await post('/streams', { title: new FormData(e.target).get('title'), game });
          close();
          sessionStorage.setItem('crestarena.stream-source', source);
          navigate('/watch/' + stream.id);
        });
      };
    },
  });
}

async function room(view, id) {
  view.innerHTML = String(html`<div class="page">
    <a href="/watch" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Live</a>
    <div class="video-wrap"><video id="video" playsinline autoplay muted></video><video id="face" class="facecam" playsinline autoplay muted hidden></video></div>
    <div class="row between" style="margin-top:12px"><div id="meta" class="grow"></div>
      <button class="btn secondary sm" id="unmute" hidden>${ic('zap')} Tap for sound</button>
      <button class="btn danger sm" id="end" hidden>End stream</button></div>
    <div class="card" style="margin-top:16px;padding:0"><div class="chat" id="chat" aria-live="polite"></div>
      ${isMember() ? html`<form id="say" class="row" style="padding:10px;border-top:1px solid var(--line)">
        <input class="input grow" name="m" data-keep="live:${id}" maxlength="300" placeholder="Say something nice…" autocomplete="off" aria-label="Chat message">
        <button class="icon-btn" aria-label="Send">${ic('send')}</button></form>`
      : html`<a class="row small" href="/membership" style="gap:8px;padding:12px;border-top:1px solid var(--line);color:inherit">${ic('sparkles')}<span class="grow">Chat is for members. <b class="brand-text">Get a plan</b> to join in.</span>${ic('chevronRight')}</a>`}</div>
  </div>`);

  const video = view.querySelector('#video');
  const face = view.querySelector('#face');
  fitVideo(video);
  videoControls(video);
  const chat = view.querySelector('#chat');
  let lk = null;
  let offApp = null;
  let isHost = false;
  let appMode = false;
  let over = false;
  const wrap = view.querySelector('.video-wrap');
  // No holiday decorations or hunt items over the video (and no animations
  // competing with the video for the phone's processor).
  document.documentElement.classList.add('watching');

  // The stream is over (the host ended it, their phone stopped sending, or an
  // admin closed it): stop the player and say so, instead of a frozen picture.
  const ended = (text) => {
    if (over || !view.isConnected) return;
    over = true;
    lk?.disconnect();
    view.querySelector('#end').hidden = true;
    view.querySelector('#unmute').hidden = true;
    view.querySelector('#meta .badge.live')?.remove();
    view.querySelector('#say')?.remove();
    wrap.innerHTML = String(html`<div class="app-live"><div class="icon-tile">${ic('tv')}</div>
      <div class="h3">This stream has ended</div><div class="small muted">${text || 'Thanks for watching.'}</div>
      <a class="btn secondary sm" href="/watch">${ic('radio')} See who else is live</a></div>`);
  };
  const offEnd = rt.on('stream_end', (d) => { if (d?.id === id) ended(isHost ? 'Your stream has ended.' : ''); });

  view.querySelector('#unmute').onclick = (e) => { video.muted = false; video.play(); e.currentTarget.hidden = true; };

  const roomName = 'stream:' + id;
  rt.joinRoom(roomName);
  const off = rt.on('chat_message', (d) => {
    if (d.room !== roomName) return;
    const el = document.createElement('div');
    el.className = 'msg';
    el.innerHTML = `<b>${esc(d.sender)}</b>${esc(d.message)}`;
    chat.append(el);
    chat.scrollTop = chat.scrollHeight;
  });
  const say = view.querySelector('#say');
  if (say) say.onsubmit = (e) => {
    e.preventDefault();
    const input = e.target.m;
    if (!input.value.trim()) return;
    rt.send('chat_message', { room: roomName, message: input.value });
    input.value = '';
  };
  const offDenied = rt.on('chat_denied', (d) => { if (d.room === roomName) toast(d.reason, 'info'); });

  try {
    // Player, ticket and stream details at the same time (was one after another).
    const [, tok, { streams }] = await Promise.all([loadScript(LIVEKIT_SRC), post(`/streams/${id}/token`), get('/streams')]);
    const { token, url } = tok;
    isHost = tok.isHost;
    const s = streams.find((x) => x.id === id);
    if (!s) return ended(), cleanup;
    view.querySelector('#meta').innerHTML = String(html`<div class="row" style="gap:10px"><div class="grow" style="min-width:0"><div class="h3 ellipsis">${s.title || 'Live'}</div><div class="small muted"><span data-player="${!isHost ? s.hostId : ''}">${s.hostName || ''}</span> <span class="badge danger live" style="margin-left:6px">Live</span> <span class="badge warn" id="reconn" hidden>Reconnecting…</span></div></div>
      ${!isHost ? tipButton({ to: s.hostId, name: s.hostName, context: 'stream', refId: s.id }) : ''}</div>`);
    bindTipButtons(view.querySelector('#meta'));

    const source = sessionStorage.getItem('crestarena.stream-source') || 'camera';
    // The app is already sending this stream (e.g. reopened from the "You're
    // live" notification): show its controls, never start the camera on top.
    appMode = isHost && appScreen && (appLiveStream() === id || source !== 'camera');
    if (appMode) offApp = await appHost(view, id, s, source === 'both');
    else {
      const L = window.LivekitClient;
      // adaptiveStream picks the quality that fits the player's size and the
      // viewer's network (weak data gets the light copy, no stalls).
      lk = new L.Room({ adaptiveStream: true, dynacast: true, disconnectOnPageLeave: true });
      // The game fills the player; the streamer's face (if any) sits in a bubble.
      const tracks = { screen: null, camera: null };
      const layout = () => {
        if (over) return;
        const { screen, camera } = tracks;
        if (screen) {
          camera?.detach(video);
          screen.attach(video);
          if (camera) camera.attach(face);
          face.hidden = !camera;
        } else {
          face.hidden = true;
          camera?.detach(face);
          camera?.attach(video);
        }
      };
      const slot = (t) => (t.source === L.Track.Source.ScreenShare ? 'screen' : 'camera');
      lk.on(L.RoomEvent.TrackSubscribed, (track) => {
        if (track.kind === 'video') { tracks[slot(track)] = track; layout(); }
        if (track.kind === 'audio') { track.attach(video); view.querySelector('#unmute').hidden = !video.muted; }
      });
      lk.on(L.RoomEvent.TrackUnsubscribed, (track) => {
        if (track.kind !== 'video') return;
        if (tracks[slot(track)] === track) tracks[slot(track)] = null;
        track.detach();
        layout();
      });
      const reconn = view.querySelector('#reconn');
      lk.on(L.RoomEvent.Reconnecting, () => { reconn.hidden = false; });
      lk.on(L.RoomEvent.Reconnected, () => { reconn.hidden = true; });
      lk.on(L.RoomEvent.Disconnected, (reason) => {
        if (reason === L.DisconnectReason.CLIENT_INITIATED) return;
        ended(reason === L.DisconnectReason.ROOM_DELETED ? '' : 'The connection was lost.');
      });
      await lk.connect(url, token);

      if (isHost) {
        const lp = lk.localParticipant;
        if (source !== 'camera') {
          await lp.setScreenShareEnabled(true, { audio: true, resolution: { width: 1920, height: 1080, frameRate: 30 } },
            { screenShareEncoding: { maxBitrate: 2_500_000, maxFramerate: 30 }, screenShareSimulcastLayers: [new L.VideoPreset(640, 360, 500_000, 30)] });
        }
        // On phones the browser encodes the camera itself: 540p at 24 fps keeps it cool.
        const phone = /android|iphone|ipad/i.test(navigator.userAgent);
        const camRes = source === 'both' ? { width: 640, height: 480, frameRate: 24 } : phone ? { width: 960, height: 540, frameRate: 24 } : undefined;
        if (source !== 'screen') await lp.setCameraEnabled(true, camRes ? { resolution: camRes } : undefined,
          phone ? { videoEncoding: { maxBitrate: 1_000_000, maxFramerate: 24 }, simulcast: false } : undefined)
          .catch((e) => { if (source === 'camera') throw e; toast("Couldn't use your camera. Streaming your screen only.", 'info'); });
        await lp.setMicrophoneEnabled(true);
        tracks.screen = lp.getTrackPublication(L.Track.Source.ScreenShare)?.track || null;
        tracks.camera = lp.getTrackPublication(L.Track.Source.Camera)?.track || null;
        layout();
        // The browser's own "Stop sharing" button: with only the screen there's
        // nothing left to show, so the stream ends; with the camera it carries on.
        lk.on(L.RoomEvent.LocalTrackUnpublished, (pub) => {
          if (pub.source !== L.Track.Source.ScreenShare || over) return;
          tracks.screen = null;
          if (tracks.camera) return layout();
          stopHosting();
        });
        const end = view.querySelector('#end');
        end.hidden = false;
        end.onclick = () => busy(end, stopHosting);
      }
    }
  } catch (e) {
    if (/ended/i.test(e?.message || '')) return ended(), cleanup;
    toastError(e);
  }

  // Ends the stream for everyone and turns off the camera, microphone and
  // screen sharing straight away.
  async function stopHosting() {
    const was = lk;
    lk = null;
    over = true;
    await was?.disconnect(true);
    await del('/streams/' + id).catch(() => {});
    navigate('/watch');
  }

  return cleanup;

  // Leaving the page: viewers stop watching. A host streaming from the
  // browser stops too (camera, microphone and screen off) and the stream ends,
  // instead of staying "live" with nothing in it. The app's screen stream keeps
  // going (you leave to play your game); End it here or from the notification.
  function cleanup() {
    document.documentElement.classList.remove('watching');
    off(); offDenied(); offEnd(); offApp?.(); rt.leaveRoom(roomName);
    if (isHost && !appMode && !over && lk) { stopHostingQuietly(); return; }
    lk?.disconnect(true);
  }
  function stopHostingQuietly() {
    const was = lk;
    lk = null;
    was.disconnect(true);
    del('/streams/' + id).catch(() => {});
  }
}

// Host in the Android app with "Screen": the app streams the phone's screen
// itself (it keeps going while you play); this page shows the status, the End
// button and the chat. Returns a cleanup function.
async function appHost(view, id, s, camera) {
  let healthTimer = 0;
  const wrap = view.querySelector('.video-wrap');
  const end = view.querySelector('#end');
  const panel = (icon, title, text, retry) => {
    wrap.innerHTML = String(html`<div class="app-live">
      <div class="icon-tile ${retry ? 'warn' : 'danger'}">${ic(icon)}</div>
      <div class="h3">${title}</div><div class="small muted">${text}</div>
      ${retry ? html`<button class="btn primary sm" id="app-retry">${ic('radio')} Start streaming</button>` : ''}</div>`);
    const b = wrap.querySelector('#app-retry');
    if (b) b.onclick = () => busy(b, start);
  };
  const start = async () => {
    panel('monitor', 'Getting ready…', 'Allow the microphone, then tap Start now when Android asks to record your screen.');
    try {
      const { token, url, appKey } = await post(`/streams/${id}/token`, { device: 'app' });
      const r = await appStartScreenStream({ url, token, streamId: id, appKey, title: s?.title, camera });
      const cam = camera && r?.camera;
      panel('radio', "You're live", (cam ? 'Your screen and face are streaming.' : 'Your screen is streaming.') + ' Open your game now. It keeps streaming while you use other apps, until you tap Stop in the notification or End here. Viewers see everything on your screen, including message pop-ups, so turn on Do Not Disturb.');
      const box = wrap.querySelector('.app-live');
      // Phones that close background apps (Tecno, Infinix, itel and others)
      // would close the stream too: ask Android to leave CrestArena running.
      if (!appBatteryOk()) {
        appRequestBattery();
        const k = Object.assign(document.createElement('button'), { className: 'btn primary sm', textContent: 'Keep CrestArena running in the background' });
        k.onclick = () => { appRequestBattery(); };
        box.append(k);
        const fix = () => { if (appBatteryOk()) { k.remove(); document.removeEventListener('crest-app-resume', fix); } };
        document.addEventListener('crest-app-resume', fix);
      }
      const hb = Object.assign(document.createElement('div'), { className: 'stream-health small' });
      box.append(hb);
      const showHealth = () => {
        const h = appStreamHealth();
        if (!h.level) { hb.textContent = ''; return; }
        const say = { good: 'Stream health: good', hot: 'Your phone is hot, so the picture is lighter to keep it smooth', network: 'Your internet is slow, so the picture is lighter to keep it smooth', phone: 'Your phone is busy, so the picture is lighter to keep it smooth' }[h.level] || '';
        hb.className = 'stream-health small ' + (h.level === 'good' ? 'brand-text' : 'warn-text');
        hb.innerHTML = String(html`<b>${say}</b><div class="tiny muted">${h.width || h.planWidth}×${h.height || h.planHeight} · ${h.fps || 0} fps · ${Math.round((h.kbps || 0) / 100) / 10} Mbps${h.uplinkKbps ? ' of ' + Math.round(h.uplinkKbps / 100) / 10 + ' Mbps upload' : ''}${h.hardware ? ' · video chip' : ' · no video chip'}</div>`);
      };
      clearInterval(healthTimer);
      healthTimer = setInterval(showHealth, 4000);
      showHealth();
      if (appCanOpenDnd()) {
        const d = Object.assign(document.createElement('button'), { className: 'btn secondary sm', textContent: 'Turn on Do Not Disturb' });
        d.onclick = appOpenDnd;
        box.append(d);
      }
      if (camera && !cam) toast('Camera not allowed, so only your screen is streaming. You can allow it in app settings.', 'info');
      if (cam) {
        let on = true;
        const b = Object.assign(document.createElement('button'), { className: 'btn secondary sm', textContent: 'Hide my face' });
        b.onclick = () => { on = !on; appSetStreamCamera(on); b.textContent = on ? 'Hide my face' : 'Show my face'; };
        box.append(b);
      }
    } catch (e) {
      const cancelled = /cancel/i.test(e.message || '');
      panel('monitor', cancelled ? 'Not streaming yet' : "Couldn't start", cancelled ? 'Android needs your OK to record the screen. Tap Start streaming and choose Start now.' : e.message, true);
    }
  };
  end.hidden = false;
  end.onclick = async () => { appStopScreenStream(); await del('/streams/' + id).catch(() => {}); navigate('/watch'); };
  // Stopped from the notification or Android's own controls.
  const stopped = (e) => { if (e.detail === id) { toast('Your stream has ended', 'info'); navigate('/watch'); } };
  window.addEventListener('crestnative:live_stopped', stopped);
  await start();
  return () => { clearInterval(healthTimer); window.removeEventListener('crestnative:live_stopped', stopped); };
}

// The player takes the shape of the stream (phone screens are wider than TV
// shape), so there are no big black bars.
function fitVideo(video) {
  const wrap = video.closest('.video-wrap');
  video.addEventListener('resize', () => {
    if (!video.videoWidth || !video.videoHeight) return;
    const r = Math.min(2.4, Math.max(0.56, video.videoWidth / video.videoHeight));
    wrap.style.aspectRatio = String(r);
  });
}

// Full screen and Fit / Fill for viewers. Always starts on Fit (the whole
// picture); Fill covers the screen and crops the edges a little. Double-tap
// the video to go in or out of full screen.
function videoControls(video) {
  const wrap = video.closest('.video-wrap');
  wrap.insertAdjacentHTML('beforeend', String(html`<div class="vctl">
    <button type="button" class="vbtn" data-fit aria-pressed="false">Fill</button>
    <button type="button" class="vbtn" data-fs aria-label="Full screen">${ic('expand')}</button></div>`));
  const fitBtn = wrap.querySelector('[data-fit]');
  const fsBtn = wrap.querySelector('[data-fs]');
  fitBtn.onclick = () => {
    const on = wrap.classList.toggle('fill');
    fitBtn.textContent = on ? 'Fit' : 'Fill';
    fitBtn.setAttribute('aria-pressed', String(on));
  };
  const isFull = () => (document.fullscreenElement || document.webkitFullscreenElement) === wrap;
  const enter = async () => {
    try {
      if (wrap.requestFullscreen) await wrap.requestFullscreen({ navigationUI: 'hide' });
      else if (wrap.webkitRequestFullscreen) wrap.webkitRequestFullscreen();
      else if (video.webkitEnterFullscreen) return video.webkitEnterFullscreen(); // iPhone: its own player
      else return;
    } catch { return; }
    // A wide stream turns the phone sideways (portrait streams stay upright).
    if (video.videoWidth >= video.videoHeight && !appSetLandscape(true)) screen.orientation?.lock?.('landscape').catch(() => {});
  };
  const exit = () => (document.exitFullscreen || document.webkitExitFullscreen)?.call(document)?.catch?.(() => {});
  fsBtn.onclick = (e) => { e.stopPropagation(); isFull() ? exit() : enter(); };
  const onChange = () => {
    if (!wrap.isConnected) return off();
    const full = isFull();
    wrap.classList.toggle('full', full);
    fsBtn.innerHTML = String(ic(full ? 'shrink' : 'expand'));
    fsBtn.setAttribute('aria-label', full ? 'Exit full screen' : 'Full screen');
    if (!full) {
      appSetLandscape(false);
      try { screen.orientation?.unlock?.(); } catch { /* not locked */ }
    }
  };
  const off = () => ['fullscreenchange', 'webkitfullscreenchange'].forEach((t) => document.removeEventListener(t, onChange));
  ['fullscreenchange', 'webkitfullscreenchange'].forEach((t) => document.addEventListener(t, onChange));
  let lastTap = 0;
  video.addEventListener('click', () => {
    const now = Date.now();
    if (now - lastTap < 320) { lastTap = 0; isFull() ? exit() : enter(); } else lastTap = now;
  });
}

function loadScript(src) {
  return new Promise((resolve, reject) => {
    if (document.querySelector(`script[src="${src}"]`)) return resolve();
    const s = Object.assign(document.createElement('script'), { src, onload: resolve, onerror: () => reject(new Error('Could not load the video player')) });
    document.head.append(s);
  });
}
