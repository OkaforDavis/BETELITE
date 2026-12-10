import { api, get, put, del } from '../api.js';
import { store } from '../store.js';
import { html, ic, avatar, money, sheet, sheetHead, busy, toast, toastError, shareLink, copyText, passwordInput, bindPasswordToggles, focusOn } from '../ui.js';
import { inviteLink } from '../invite.js';
import { gameIdSheet } from '../gameid.js';
import { tierBadge, TIER_NAMES } from '../components.js';
import { soundOn, setSound, matchSound } from '../alert.js';

const holidaysOn = () => { try { return localStorage.getItem('crestarena.holidays') !== 'off'; } catch { return true; } };
import { phoneGuide } from '../phoneguide.js';
import { inApp, appRelease, appDownloadSheet, nativeInfo } from '../native.js';
import { APP_VERSION, canInstallAgain, promptInstall, pushState, enablePush, disablePush, isIOS, onInstallable } from '../pwa.js';
import { signOut, sendVerification, reloadVerification, hasPassword, changePassword, sendPasswordReset } from '../auth.js';
import { refreshProfile } from '../app.js';
import { resetTours } from '../tour.js';
import { navigate } from '../router.js';

export default async function profilePage(view, { query }) {
  const [{ matches }, ref] = await Promise.all([
    get('/matches/mine').catch(() => ({ matches: [] })),
    get('/referrals').catch(() => ({ code: '' })),
  ]);

  function draw() {
    const p = store.get().profile;
    const games = store.get().games;
    const done = matches.filter((m) => m.status === 'confirmed');
    const wins = done.filter((m) => m.winnerId === p.id).length;
    const ps = pushState();
    const pushOn = ps === 'granted' && p.pushEnabled;

    view.innerHTML = String(html`<div class="page">
      <div class="row" style="gap:16px">
        <button class="avatar-edit" id="photo" aria-label="Change profile photo">${avatar(p.username, p.avatarUrl, 'lg me')}<span class="cam">${ic('camera')}</span></button>
        <div class="grow"><div class="row" style="gap:8px"><div class="h2 ellipsis">${p.username}</div>${tierBadge(p.tier)}</div><div class="small muted ellipsis">${p.email}</div>
          <div class="tiny faint" style="margin-top:2px">Member since ${new Date(p.createdAt).toLocaleDateString(undefined, { month: 'short', year: 'numeric' })}</div></div>
        <button class="btn secondary sm" id="edit">Edit</button>
      </div>

      ${!p.emailVerified && p.email ? html`<div class="card highlight" style="margin-top:20px">
        <div class="row" style="align-items:flex-start"><div class="icon-tile warn">${ic("alert")}</div>
          <div class="grow"><div class="h3">Verify your email</div>
          <div class="small muted" style="margin-top:2px">We'll send a link to <b>${p.email}</b>. Verifying protects your account and is needed for withdrawals${p.adminPending ? " and to unlock the admin dashboard" : ""}.</div></div></div>
        <div class="grid-2" style="margin-top:14px"><button class="btn secondary sm" id="verify-send">Send link</button><button class="btn primary sm" id="verify-check">I've verified</button></div>
      </div>` : ""}

      <div class="grid-3" style="margin-top:20px">
        <div class="stat"><div class="v num">${done.length}</div><div class="k">Played</div></div>
        <div class="stat"><div class="v num brand-text">${wins}</div><div class="k">Wins</div></div>
        <div class="stat"><div class="v num">${done.length ? Math.round((wins / done.length) * 100) : 0}%</div><div class="k">Win rate</div></div>
      </div>

      <section class="section" id="games">
        <div class="section-head"><h2 class="h2">Game IDs</h2></div>
        <p class="small muted" style="margin:-4px 0 12px">Your in-game names are how we verify match screenshots. They lock after your first match.</p>
        <div class="list">${games.map((g) => {
          const gp = p.gameProfiles.find((x) => x.game === g.id);
          return html`<button class="list-row" data-game="${g.id}" ${gp?.locked ? 'aria-disabled="true"' : ''}>
            <div class="icon-tile ${gp ? 'brand' : ''}">${ic('gamepad')}</div>
            <div class="grow"><div class="h3">${g.name}</div><div class="small ${gp ? '' : 'faint'}">${gp ? gp.gamertag + (gp.inGameId ? ' · ID ' + gp.inGameId : '') : 'Not added'}</div></div>
            ${gp?.locked ? ic('lock', 'chev') : html`<span class="small brand-text">${gp ? 'Edit' : 'Add'}</span>`}</button>`;
        })}</div>
      </section>

      <section class="section">
        <div class="section-head"><h2 class="h2">Notifications</h2></div>
        <div class="list">
          <div class="list-row"><div class="icon-tile">${ic('bell')}</div>
            <div class="grow"><div class="h3">Match alerts</div><div class="small muted">${
              ps === 'install-first' ? 'Install the app to your Home Screen first (iPhone)' :
              ps === 'denied' ? 'Blocked in your browser settings' :
              ps === 'unsupported' ? 'Not supported on this browser' : 'Challenges, results, payouts and new tournaments'}</div></div>
            <label class="switch"><input type="checkbox" id="push" ${pushOn ? 'checked' : ''} ${ps === 'unsupported' || ps === 'denied' ? 'disabled' : ''} aria-label="Match alerts"><span></span></label>
          </div>
          <button class="list-row" id="phone-guide" type="button" style="width:100%;text-align:left;color:inherit"><div class="icon-tile">${ic('phone')}</div>
            <div class="grow"><div class="h3">Make notifications reliable</div><div class="small muted">Stop your phone from blocking alerts, and send a test</div></div>${ic('chevronRight', 'chev')}</button>
          <div class="list-row"><div class="icon-tile">${ic('bellRing')}</div>
            <div class="grow"><div class="h3">Match sound</div><div class="small muted">"Gling-zzz" when an opponent is ready, while the app is open. <button class="link" id="test-sound" type="button">Play it</button></div></div>
            <label class="switch"><input type="checkbox" id="sound" ${soundOn() ? 'checked' : ''} aria-label="Match sound"><span></span></label>
          </div>
          <div class="list-row"><div class="icon-tile">${ic('sparkles')}</div>
            <div class="grow"><div class="h3">Holiday effects</div><div class="small muted">Festive logo, snow and hidden gifts on holidays like Christmas and Independence Day.</div></div>
            <label class="switch"><input type="checkbox" id="holidays" ${holidaysOn() ? 'checked' : ''} aria-label="Holiday effects"><span></span></label>
          </div>
          <div class="list-row"><div class="icon-tile">${ic('file')}</div>
            <div class="grow"><div class="h3">Email updates</div><div class="small muted">Receipts and important account emails</div></div>
            <label class="switch"><input type="checkbox" id="email" ${p.emailEnabled ? 'checked' : ''} aria-label="Email updates"><span></span></label>
          </div>
        </div>
      </section>

      ${ref.code ? html`<section class="section">
        <div class="section-head"><h2 class="h2">Invite friends</h2></div>
        <div class="card">
          <p class="small muted">Share your link. When a friend joins and buys their first membership, you get
            <b class="brand-text">${money(ref.inviterReward, ref.currency)}</b> and they get <b class="brand-text">${money(ref.friendReward, ref.currency)}</b>.</p>
          <div class="row" style="margin-top:14px;gap:8px">
            <input class="input grow" readonly value="${inviteLink(ref.code)}" aria-label="Your invite link" style="font-size:14px">
            <button class="btn secondary sm" id="copy-link" aria-label="Copy link">${ic('copy')}</button>
          </div>
          <button class="btn primary block" id="share" style="margin-top:10px">${ic('share')} Share invite</button>
          <div class="grid-3" style="margin-top:14px">
            <div><div class="tiny faint">JOINED</div><div class="h3 num">${ref.referrals || 0}</div></div>
            <div><div class="tiny faint">PLAYED</div><div class="h3 num">${ref.rewarded || 0}</div></div>
            <div><div class="tiny faint">EARNED</div><div class="h3 num brand-text">${money(ref.earned || 0, ref.currency)}</div></div>
          </div>
          <p class="tiny faint" style="margin-top:10px">Your code: <b class="num" style="letter-spacing:.08em">${ref.code}</b></p>
        </div>
        ${ref.referredBy ? html`<p class="small muted" style="margin-top:10px">You were invited by <b>${ref.referredBy}</b>.</p>` : ''}
        ${ref.canClaim ? html`<form class="card flat" id="claim" style="margin-top:12px">
          <div class="h3">Invited by a friend?</div>
          <p class="small muted" style="margin-top:2px">Add their code in your first 7 days, before your first membership.</p>
          <div class="row" style="margin-top:10px;gap:8px">
            <input class="input grow" name="code" maxlength="12" autocapitalize="characters" autocomplete="off" placeholder="Invite code" required>
            <button class="btn secondary">Apply</button></div></form>` : ''}
      </section>` : ''}

      <section class="section">
        <div class="section-head"><h2 class="h2">App</h2></div>
        <div class="list">
          <div id="get-app"></div>
          ${inApp ? html`<div class="list-row"><div class="icon-tile brand">${ic('phone')}</div><div class="grow"><div class="h3">CrestArena app</div><div class="small muted">Version ${nativeInfo().version || '?'} · alerts by ${nativeInfo().push === 'fcm' ? 'Google delivery' : 'own connection'}</div></div></div>` : ''}
          ${canInstallAgain() ? html`<button class="list-row" id="install"><div class="icon-tile brand">${ic('phone')}</div>
            <div class="grow"><div class="h3">Install CrestArena</div><div class="small muted">${isIOS ? 'Add to your iPhone Home Screen' : 'Full-screen app with notifications'}</div></div>${ic('chevronRight', 'chev')}</button>` : ''}
          ${p.isAdmin ? html`<a class="list-row" href="/admin" style="color:inherit"><div class="icon-tile warn">${ic('shield')}</div><div class="grow h3">Admin dashboard</div>${ic('chevronRight', 'chev')}</a>` : ''}
          <button class="list-row" id="paysettings" style="color:inherit"><div class="icon-tile">${ic('coins')}</div><div class="grow" style="text-align:left"><div class="h3">Payment currency &amp; country</div><div class="small muted">Pay in naira or cedis; move your wallet if you relocate</div></div>${ic('chevronRight', 'chev')}</button>
          <a class="list-row" href="/messages" style="color:inherit"><div class="icon-tile">${ic('chat')}</div><div class="grow"><div class="h3">Messages</div><div class="small muted">Chat with players from your cups, matches and teams</div></div>${ic('chevronRight', 'chev')}</a>
          <a class="list-row" href="/teams" style="color:inherit"><div class="icon-tile">${ic('users')}</div><div class="grow"><div class="h3">My teams</div><div class="small muted">2v2 to 5v5: make a team, invite players, accept invites</div></div>${ic('chevronRight', 'chev')}</a>
          <a class="list-row" href="/support" style="color:inherit"><div class="icon-tile">${ic('flag')}</div><div class="grow"><div class="h3">Help &amp; complaints</div><div class="small muted">Message an admin about a match, payment or player</div></div>${ic('chevronRight', 'chev')}</a>
          <a class="list-row" href="/membership" style="color:inherit"><div class="icon-tile brand">${ic('sparkles')}</div><div class="grow"><div class="h3">Membership</div><div class="small muted">${TIER_NAMES[p.tier] || 'Free'} plan · tournament entries</div></div>${ic('chevronRight', 'chev')}</a>
          <a class="list-row" href="/watch" style="color:inherit"><div class="icon-tile">${ic('radio')}</div><div class="grow h3">Live streams</div>${ic('chevronRight', 'chev')}</a>
          <button class="list-row" id="tours-reset"><div class="icon-tile">${ic('info')}</div>
            <div class="grow" style="text-align:left"><div class="h3">Show app tips again</div><div class="small muted">Replay the quick guides on each page</div></div>${ic('chevronRight', 'chev')}</button>
          <button class="list-row" id="update"><div class="icon-tile">${ic('refresh')}</div>
            <div class="grow"><div class="h3">Check for updates</div><div class="small muted">Version ${APP_VERSION}</div></div></button>
        </div>
      </section>

      <section class="section">
        <div class="section-head"><h2 class="h2">Privacy & legal</h2></div>
        <div class="list">
          ${[['Terms of Service', 'terms'], ['Privacy Policy', 'privacy'], ['Cookie Policy', 'cookies'], ['Responsible Gaming', 'responsible-gaming']].map(([t, f]) =>
            html`<a class="list-row" href="/legal/${f}.html" target="_blank" style="color:inherit"><div class="icon-tile">${ic('file')}</div><div class="grow h3">${t}</div>${ic('external', 'chev')}</a>`)}
          ${hasPassword() ? html`<button class="list-row" id="password"><div class="icon-tile">${ic('lock')}</div>
            <div class="grow"><div class="h3">Change password</div><div class="small muted">Keep your account safe</div></div>${ic('chevronRight', 'chev')}</button>` : ''}
          <button class="list-row" id="export"><div class="icon-tile">${ic('download')}</div>
            <div class="grow"><div class="h3">Download my data</div><div class="small muted">Everything we store about you, as a file</div></div></button>
          <button class="list-row" id="delete"><div class="icon-tile danger">${ic('trash')}</div>
            <div class="grow"><div class="h3 danger-text">Delete account</div><div class="small muted">Permanently remove your personal data</div></div></button>
        </div>
      </section>

      <button class="btn secondary block" id="logout" style="margin-top:24px">${ic('logout')} Sign out</button>
      <p class="center tiny faint" style="margin-top:16px">CrestArena ${APP_VERSION} · 18+ · Play responsibly</p>
      <p class="center" style="margin-top:8px"><a class="made-by" href="https://webcrest.app" target="_blank" rel="noopener">Designed by <span class="wc"><span class="wc-w">W</span><span class="wc-rest">ebCrest</span></span></a></p>
    </div>`);

    view.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => {
      const gp = p.gameProfiles.find((x) => x.game === b.dataset.game);
      if (gp?.locked) return toast('This name is locked because you have played with it. Contact support to change it.', 'info');
      gameIdSheet(b.dataset.game, draw);
    }));

    view.querySelector('#verify-send')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
      await sendVerification();
      toast('Check your inbox (and spam folder) for the link, then come back and tap "I’ve verified".', 'ok', 'Link sent');
    }));
    view.querySelector('#verify-check')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
      if (!(await reloadVerification())) return toast('Not verified yet. Open the link in the email first.', 'info');
      await refreshProfile();
      toast(store.get().profile.isAdmin ? 'Email verified. Admin dashboard unlocked.' : 'Email verified.');
      draw();
    }));
    view.querySelector('#phone-guide').onclick = () => phoneGuide();
    view.querySelector('#edit').onclick = () => editProfile(draw);
    view.querySelector('#photo').onclick = () => photoSheet(draw);
    view.querySelector('#push').onchange = async (e) => {
      const on = e.target.checked;
      if (on) {
        const ok = await enablePush();
        if (ok) await api('POST', '/user/settings/update', { pushEnabled: true }).catch(() => {});
        e.target.checked = ok;
        if (ok && !isIOS) phoneGuide();
      } else {
        await disablePush();
        await api('POST', '/user/settings/update', { pushEnabled: false }).catch(() => {});
        toast('Match alerts turned off', 'info');
      }
      refreshProfile();
    };
    view.querySelector('#sound').onchange = (e) => { setSound(e.target.checked); if (e.target.checked) matchSound(); };
    view.querySelector('#holidays').onchange = (e) => {
      try { localStorage.setItem('crestarena.holidays', e.target.checked ? 'on' : 'off'); } catch { /* private mode */ }
      if (window.CrestHolidays) window.CrestHolidays.setEnabled(e.target.checked);
      else if (e.target.checked) location.reload(); // load the theme if today is a holiday
    };
    view.querySelector('#test-sound').onclick = () => { if (!soundOn()) { setSound(true); view.querySelector('#sound').checked = true; } matchSound(); };
    view.querySelector('#email').onchange = (e) => api('POST', '/user/settings/update', { emailEnabled: e.target.checked }).then(refreshProfile).catch(toastError);
    view.querySelector('#share')?.addEventListener('click', () => {
      const url = inviteLink(ref.code);
      const text = `Join me on CrestArena: free 1v1s and tournaments with real prizes. Sign up with my link and get ${money(ref.friendReward, ref.currency)} when you buy your first membership:`;
      shareLink({ title: 'CrestArena', text, url });
    });
    view.querySelector('#copy-link')?.addEventListener('click', () => {
      copyText(inviteLink(ref.code), 'Invite link copied');
    });
    view.querySelector('#claim')?.addEventListener('submit', (e) => {
      e.preventDefault();
      busy(e.target.querySelector('button'), async () => {
        const { referredBy } = await api('POST', '/referrals/claim', { code: new FormData(e.target).get('code') });
        Object.assign(ref, { referredBy, canClaim: false });
        toast(`You'll get ${money(ref.friendReward, ref.currency)} after you buy your first membership.`, 'ok', `Invited by ${referredBy}`);
        draw();
      });
    });
    view.querySelector('#install')?.addEventListener('click', promptInstall);
    appRelease().then((rel) => {
      const slot = view.querySelector('#get-app');
      if (!rel || !slot) return;
      slot.outerHTML = String(html`<button class="list-row" id="get-app-btn" style="width:100%;text-align:left;color:inherit"><div class="icon-tile brand">${ic('download')}</div>
        <div class="grow"><div class="h3">Get the Android app</div><div class="small muted">Loudest alerts with our own sound, even when closed</div></div>${ic('chevronRight', 'chev')}</button>`);
      view.querySelector('#get-app-btn').onclick = () => appDownloadSheet(rel);
    });
    view.querySelector('#paysettings')?.addEventListener('click', async () => (await import('../paysettings.js')).paySettingsSheet());
    view.querySelector('#tours-reset').onclick = () => { resetTours(); toast('Tips are back on. Each page shows its guide again.'); navigate('/'); };
    view.querySelector('#update').onclick = async () => {
      const reg = await navigator.serviceWorker?.getRegistration();
      await reg?.update().catch(() => {});
      const { version } = await get('/version').catch(() => ({}));
      if (version && version !== APP_VERSION) location.reload();
      else toast("You're on the latest version");
    };
    view.querySelector('#export').onclick = (e) => busy(e.currentTarget, async () => {
      const res = await api('GET', '/me/export', undefined, { raw: true });
      if (!res.ok) throw new Error('Could not prepare your data. Please try again.');
      const blob = await res.blob();
      const a = Object.assign(document.createElement('a'), { href: URL.createObjectURL(blob), download: 'crestarena-my-data.json' });
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 2000);
    });
    view.querySelector('#delete').onclick = () => deleteAccount();
    view.querySelector('#password')?.addEventListener('click', passwordSheet);
    view.querySelector('#logout').onclick = () => signOut();
  }

  draw();
  // Links like /profile?section=invite open the right part of the page.
  const SECTIONS = { games: '#games', photo: '#photo', invite: '#copy-link', alerts: '#push', payout: '#paysettings', app: '#get-app', email: '#email' };
  const target = view.querySelector(SECTIONS[query.section] || '#none');
  focusOn(query.section === 'photo' ? target : target?.closest('.card, .list-row, section') || target);
  return onInstallable(draw); // show the install row when Chrome says it's possible
}

function editProfile(onDone) {
  const p = store.get().profile;
  sheet(String(html`${sheetHead('Edit profile')}
    <form id="ep"><label class="field"><span class="label">Display name</span>
      <input class="input" name="username" maxlength="24" minlength="3" required value="${p.username}"></label>
      <p class="hint">This is what other players see. Your in-game names are set under Game IDs.</p>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Save</button></div></form>`), {
    label: 'Edit profile',
    onMount(root, close) {
      root.querySelector('#ep').onsubmit = (e) => {
        e.preventDefault();
        busy(e.target.querySelector('[type=submit]'), async () => {
          const { profile } = await put('/me', { username: new FormData(e.target).get('username') });
          store.set({ profile });
          close(); toast('Profile updated'); onDone();
        });
      };
    },
  });
}

function passwordSheet() {
  sheet(String(html`${sheetHead('Change password')}
    <form id="pw">
      <label class="field" style="margin-top:0"><span class="label">Current password</span>${passwordInput({ name: 'current', autocomplete: 'current-password' })}</label>
      <label class="field"><span class="label">New password</span>${passwordInput({ name: 'next', autocomplete: 'new-password', placeholder: 'At least 8 characters', minlength: 8 })}</label>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Save new password</button>
        <button class="btn ghost block" type="button" id="forgot">Forgot your current password?</button></div>
    </form>`), {
    label: 'Change password',
    onMount(root, close) {
      bindPasswordToggles(root);
      root.querySelector('#pw').onsubmit = (e) => {
        e.preventDefault();
        const f = new FormData(e.target);
        busy(e.target.querySelector('[type=submit]'), async () => {
          await changePassword(String(f.get('current')), String(f.get('next')));
          close(); toast('Password changed');
        });
      };
      root.querySelector('#forgot').onclick = (e) => busy(e.currentTarget, async () => {
        await sendPasswordReset();
        close(); toast('We sent a reset link to your email.', 'ok', 'Check your inbox');
      });
    },
  });
}

function deleteAccount() {
  sheet(String(html`${sheetHead('Delete account')}
    <div class="notice danger">${ic('alert')}<div class="small"><b>This can't be undone.</b> Your profile, game IDs and notifications are deleted and you are signed out.
      We keep anonymised payment records only as long as the law requires.</div></div>
    <ul class="checklist" style="margin-top:14px">
      <li class="ok">${ic('check')}<span>Withdraw your balance first</span></li>
      <li class="ok">${ic('check')}<span>Finish or cancel open matches, challenges and withdrawals</span></li>
    </ul>
    <form id="del" style="margin-top:16px"><label class="field"><span class="label">Type DELETE to confirm</span>
      <input class="input" name="confirm" autocomplete="off" autocapitalize="characters"></label>
      <div class="sheet-actions"><button class="btn danger block" type="submit">Delete my account</button></div></form>`), {
    label: 'Delete account',
    onMount(root) {
      root.querySelector('#del').onsubmit = (e) => {
        e.preventDefault();
        if (new FormData(e.target).get('confirm') !== 'DELETE') return toast('Type DELETE to confirm', 'err');
        busy(e.target.querySelector('[type=submit]'), async () => {
          await del('/me');
          toast('Your account has been deleted.', 'info');
          setTimeout(() => signOut(), 1200);
        });
      };
    },
  });
}

// Crop to a centred square and shrink on the phone before uploading, so the
// upload is small and fast on mobile data. The server re-processes it anyway.
async function squareJpeg(file, size = 512) {
  const bitmap = await createImageBitmap(file).catch(() => null);
  if (!bitmap) throw new Error("We couldn't open that image. Try a JPG or PNG photo.");
  const side = Math.min(bitmap.width, bitmap.height);
  const canvas = Object.assign(document.createElement('canvas'), { width: size, height: size });
  canvas.getContext('2d').drawImage(bitmap, (bitmap.width - side) / 2, (bitmap.height - side) / 2, side, side, 0, 0, size, size);
  bitmap.close?.();
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.9));
}

function photoSheet(onDone) {
  const p = store.get().profile;
  sheet(String(html`${sheetHead('Profile photo', 'Shown to other players on matches and challenges')}
    <div class="center" style="margin:6px 0 18px" id="preview">${avatar(p.username, p.avatarUrl, 'xl me')}</div>
    <input type="file" id="photo-file" accept="image/jpeg,image/png,image/webp" class="sr-only">
    <p class="hint center">Use a clear photo of yourself or your gaming logo. No offensive images; they'll be removed.</p>
    <div class="sheet-actions">
      <button class="btn primary block" id="pick">${ic('camera')} Choose photo</button>
      <button class="btn primary block" id="save" hidden>${ic('check')} Save photo</button>
      ${p.avatarUrl ? html`<button class="btn danger block" id="remove">${ic('trash')} Remove photo</button>` : ''}
      <button class="btn ghost block" data-close>Cancel</button>
    </div>`), {
    label: 'Profile photo',
    onMount(root, close) {
      const input = root.querySelector('#photo-file');
      const pick = root.querySelector('#pick');
      const save = root.querySelector('#save');
      let blob = null;
      pick.onclick = () => input.click();
      input.onchange = async () => {
        const file = input.files[0];
        if (!file) return;
        if (file.size > 20 * 1024 * 1024) return toast('That photo is too large', 'err');
        try {
          blob = await squareJpeg(file);
        } catch (e) { return toastError(e); }
        const url = URL.createObjectURL(blob);
        root.querySelector('#preview').innerHTML = String(html`<div class="avatar xl me"><img src="${url}" alt="New photo"></div>`);
        pick.innerHTML = String(html`${ic('image')} Choose a different photo`);
        pick.classList.replace('primary', 'secondary');
        save.hidden = false;
      };
      save.onclick = () => busy(save, async () => {
        const fd = new FormData();
        fd.append('image', blob, 'avatar.jpg');
        const { avatarUrl } = await api('PUT', '/me/avatar', fd, { form: true });
        store.set({ profile: { ...store.get().profile, avatarUrl } });
        close(); toast('Profile photo updated'); onDone();
      });
      root.querySelector('#remove')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
        await del('/me/avatar');
        store.set({ profile: { ...store.get().profile, avatarUrl: '' } });
        close(); toast('Profile photo removed'); onDone();
      }));
    },
  });
}
