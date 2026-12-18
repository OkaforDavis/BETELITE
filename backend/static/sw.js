// CrestArena service worker. The server stamps the build version below, so
// every deploy installs a new worker and the app shows "New version available".
const VERSION = '__APP_VERSION__';
const CACHE = 'crestarena-' + VERSION;
// File fingerprints stamped by the server ("/js/app.js" → hash). After a
// deploy only files whose fingerprint changed are downloaded again; the rest
// are copied from the previous version's cache.
const HASHES = /*__ASSET_HASHES__*/ {};
const SHELL = [
  '/',
  '/css/app.css',
  '/js/app.js', '/js/typing.js', '/js/landing.js', '/js/gamebrand.js', '/js/pages/adminuser.js', '/js/pages/clips.js', '/js/pages/communities.js',
  '/js/social.js', '/js/pages/messages.js', '/js/phoneguide.js', '/js/native.js', '/js/api.js', '/js/store.js', '/js/ui.js', '/js/icons.js', '/js/router.js', '/js/teams.js', '/js/pages/teams.js',
  '/js/realtime.js', '/js/pwa.js', '/js/auth.js', '/js/consent.js', '/js/components.js', '/js/gameid.js', '/js/invite.js', '/js/skeletons.js', '/js/progress.js', '/js/pull.js',
  '/js/pages/home.js', '/js/pages/play.js', '/js/pages/match.js', '/js/pages/tournaments.js',
  '/js/pages/tournament.js', '/js/pages/wallet.js', '/js/pages/profile.js', '/js/pages/notifications.js',
  '/js/pages/watch.js', '/js/tips.js', '/js/sponsors.js', '/js/sponsor.js', '/js/room.js', '/js/chat.js', '/js/alert.js', '/js/roomsettings.js', '/js/holidays.js', '/js/tour.js', '/js/pages/admin.js', '/js/pages/membership.js', '/js/pages/support.js', '/js/paysettings.js',
  '/icons/icon-192.png', '/icons/icon-512.png', '/icons/mark.png', '/icons/badge-96.png', '/icons/wordmark.png', '/icons/apple-touch-icon.png',
  '/manifest.json',
  '/legal/terms.html', '/legal/privacy.html', '/legal/cookies.html', '/legal/responsible-gaming.html',
];

self.addEventListener('install', (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(CACHE);
    const old = await Promise.all((await caches.keys())
      .filter((k) => k.startsWith('crestarena-') && k !== CACHE).map((k) => caches.open(k)));
    // Cache what we can; one missing file must not block the update.
    await Promise.allSettled(SHELL.map(async (url) => {
      const hash = HASHES[url];
      if (hash) {
        for (const c of old) {
          const hit = await c.match(url);
          if (hit && hit.headers.get('x-crest-hash') === hash) return cache.put(url, hit);
        }
      }
      const res = await fetch(new Request(url, { cache: 'reload' }));
      if (!res.ok) throw new Error(url + ' ' + res.status);
      if (!hash) return cache.put(url, res);
      const headers = new Headers(res.headers);
      headers.set('x-crest-hash', hash);
      return cache.put(url, new Response(await res.blob(), { status: res.status, statusText: res.statusText, headers }));
    }));
  })());
  // Do not skipWaiting automatically: the app asks the user first.
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k.startsWith('crestarena-') && k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('message', (event) => {
  if (event.data?.type === 'SKIP_WAITING') self.skipWaiting();
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);

  // Never cache API or WebSocket traffic: balances and results must be live.
  if (url.origin === location.origin && (url.pathname.startsWith('/api/') || url.pathname === '/ws')) return;

  // App pages: network first, fall back to the cached shell when offline.
  if (req.mode === 'navigate') {
    if (url.pathname.startsWith('/legal/')) {
      event.respondWith(fetch(req).catch(() => caches.match(req)));
      return;
    }
    event.respondWith(fetch(req).catch(() => caches.match('/')));
    return;
  }

  // Same-origin static files: cache first (cache is per version).
  if (url.origin === location.origin) {
    event.respondWith(
      caches.match(req, { ignoreSearch: true }).then((hit) =>
        hit || fetch(req).then((res) => {
          if (res.ok) { const copy = res.clone(); caches.open(CACHE).then((c) => c.put(req, copy)); }
          return res;
        })
      )
    );
    return;
  }

  // Google Fonts: cache for offline use.
  if (url.hostname.endsWith('fonts.googleapis.com') || url.hostname.endsWith('fonts.gstatic.com')) {
    event.respondWith(
      caches.open('crestarena-fonts').then((c) =>
        c.match(req).then((hit) => hit || fetch(req).then((res) => { c.put(req, res.clone()); return res; }))
      )
    );
  }
});

// ── Push notifications (Android + iOS 16.4+ home-screen app) ─────────
self.addEventListener('push', (event) => {
  let data = {};
  try { data = event.data ? event.data.json() : {}; } catch { data = { body: event.data?.text() }; }
  event.waitUntil(showPush(data));
});

// Buzz patterns. Websites can't choose the sound of a notification when the
// app is closed, so the buzz is what makes ours recognisable.
const BUZZ = {
  ping: [300, 120, 300, 120, 700, 200, 300, 120, 300],          // "I'm ready" match alert
  admin: [600, 150, 600, 150, 600, 300, 1000, 200, 600, 150, 600], // admin alerts: longest
  chat: [250, 90, 250, 90, 450],                                  // every chat message
  normal: [300, 120, 300],
};

async function showPush(data) {
  const title = data.title || 'CrestArena';
  const ping = data.tag === 'match_ping';
  const admin = data.level === 'admin';
  const chat = data.kind === 'chat';
  const url = data.url || '/';
  const wins = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
  wins.forEach((c) => c.postMessage({ type: 'push', payload: data }));
  // Looking at that exact chat right now? The app already shows it and plays the sound.
  const path = url.split('?')[0];
  if (chat && wins.some((c) => c.focused && c.visibilityState === 'visible' && new URL(c.url).pathname === path)) return;

  let body = data.body || data.message || '';
  let lines = [];
  if (chat) {
    // One notification per chat: keep the last few lines and a count.
    const old = await self.registration.getNotifications({ tag: data.tag });
    const prev = old[0]?.data || {};
    lines = [...(prev.lines || []), data.line || body].slice(-5);
    const count = (prev.count || 0) + 1;
    body = count > 1 ? `${count} new messages\n${lines.slice(-3).join('\n')}` : lines[0];
    data.count = count;
  }
  return self.registration.showNotification(title, {
    body,
    icon: '/icons/icon-192.png',
    badge: '/icons/badge-96.png',
    tag: data.tag || 'crestarena',
    renotify: true,
    silent: false,
    vibrate: ping ? BUZZ.ping : admin ? BUZZ.admin : chat ? BUZZ.chat : BUZZ.normal,
    // Admin alerts and "I'm ready" alerts stay on screen until tapped.
    requireInteraction: ping || admin,
    timestamp: Date.now(),
    actions: ping ? [{ action: 'open', title: 'Open match' }] : chat ? [{ action: 'open', title: 'Reply' }] : admin ? [{ action: 'open', title: 'Open' }] : [],
    data: { url, lines, count: data.count || 0 },
  });
}

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const url = event.notification.data?.url || '/';
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      for (const client of list) {
        if (new URL(client.url).origin === location.origin && 'focus' in client) {
          client.postMessage({ type: 'navigate', url });
          return client.focus();
        }
      }
      return self.clients.openWindow(url);
    })
  );
});
