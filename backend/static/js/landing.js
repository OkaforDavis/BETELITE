// Front page for visitors who aren't signed in: what CrestArena offers, live
// tournaments with real prizes, how it works. Every button leads to sign-up.
import { API_BASE } from './api.js';
import { html, ic } from './ui.js';
import { renderAuth } from './auth.js';
import { rememberNext, setNextName } from './next.js';
import { GAMES, ORDER, gameCard, gameArt, gameIcon, trailerSheet, PUBLISHER_NOTE, formatLabel } from './gamebrand.js';
const naira = (m) => '₦' + Math.round(m / 100).toLocaleString('en-NG');
const cedi = (m) => '₵' + Math.round(m / 100).toLocaleString('en-GH');

function prizeLine(t) {
  const p = t.fixedPrizes || {};
  const n = p.NGN?.[0], g = p.GHS?.[0];
  if (n && g) return html`<b>${naira(n)}</b><span class="faint"> · ${cedi(g)}</span>`;
  if (n) return html`<b>${naira(n)}</b>`;
  if (g) return html`<b>${cedi(g)}</b>`;
  return html`<b>Prizes</b>`;
}

function cupCard(t) {
  const pct = Math.min(100, Math.round((t.playerCount / Math.max(t.maxPlayers, 1)) * 100));
  const left = t.maxPlayers - t.playerCount;
  return html`<button class="lp-cup" type="button" data-join data-cup="${t.id}" data-cup-name="${t.name}">
    <div class="lp-cup-top">${t.coverUrl ? html`<img src="${API_BASE}${t.coverUrl}" alt="" loading="lazy" decoding="async">`
      : gameArt(t.game) ? html`<img src="${gameArt(t.game)}" alt="" loading="lazy" decoding="async"><div class="lp-cup-tint"></div>` : html`<div class="lp-cup-fallback">${ic('trophy')}</div>`}
      <span class="lp-chip">${formatLabel(t.game, t.format)}</span>${t.status === 'active' ? html`<span class="lp-chip live">Live</span>` : ''}</div>
    <div class="lp-cup-body">
      <div class="lp-cup-name">${t.name}</div>
      <div class="small muted">${t.gameName}${t.hostName ? ` · hosted by ${t.hostName}` : ' · by CrestArena'}</div>
      <div class="lp-cup-row"><div><div class="tiny faint">1ST PRIZE</div><div class="lp-prize">${prizeLine(t)}</div></div>
        <div style="text-align:right"><div class="tiny faint">${t.status === 'open' ? 'SPOTS LEFT' : 'PLAYERS'}</div><div class="h3 num">${t.status === 'open' ? left : t.playerCount}</div></div></div>
      <div class="progress" style="margin-top:10px"><span style="width:${pct}%"></span></div>
      <div class="lp-cup-cta">${t.status === 'open' ? 'Join free' : 'Watch'} ${ic('chevronRight')}</div>
    </div></button>`;
}

export function renderLanding(root) {
  root.innerHTML = String(html`<div class="lp">
    <header class="lp-bar"><img class="lp-logo" src="/icons/wordmark.png" alt="CrestArena" height="24">
      <button class="btn secondary sm" data-signin type="button">Sign in</button></header>

    <section class="lp-hero">
      <div class="lp-hero-art" aria-hidden="true">${['codm', 'fc_mobile', 'free_fire'].map((g, i) => html`<div class="lp-stack s${i}" style="--gc:${GAMES[g].color}"><img src="${gameArt(g)}" alt="" decoding="async"><img class="lp-stack-ico" src="${gameIcon(g)}" alt=""></div>`)}</div>
      <div class="lp-eyebrow">${ic('sparkles')} Ghana &amp; Nigeria · 18+</div>
      <h1 class="lp-h1">Play the games you love.<br><span class="brand-text">Win real cash prizes.</span></h1>
      <p class="lp-sub">Free tournaments, 1v1s and team matches in FC Mobile, eFootball, DLS, Call of Duty: Mobile, Free Fire, PUBG Mobile, Mobile Legends and Blood Strike. Prizes in naira and cedis.</p>
      <div class="lp-ctas"><button class="btn primary lg" data-join type="button">${ic('trophy')} Join free</button>
        <a class="btn secondary lg" href="#lp-cups">See tournaments</a></div>
      <ul class="lp-trust"><li>${ic('checkCircle')} Free to join</li><li>${ic('shield')} AI-verified results</li><li>${ic('bank')} Paid to MoMo &amp; bank</li></ul>
    </section>

    <section class="lp-section lp-first" id="lp-cups">
      <div class="lp-head"><h2 class="lp-h2">Tournaments open now</h2><span class="small muted" id="lp-count"></span></div>
      <div class="lp-cups" id="lp-cup-list">${[1, 2, 3].map(() => html`<div class="lp-cup sk"></div>`)}</div>
    </section>

    <section class="lp-section" aria-labelledby="lp-games-h">
      <h2 class="lp-h2" id="lp-games-h">Pick your game</h2>
      <div class="gcards">${ORDER.map(gameCard)}</div>
    </section>

    <section class="lp-section">
      <h2 class="lp-h2">Everything you can play for</h2>
      <div class="lp-features">
        ${[
          ['trophy', 'Cash-prize tournaments', 'Knockouts, points and leagues with fixed prizes in ₦ and ₵. Up to the 64-player End-of-Month Platter.'],
          ['swords', '1v1 and bounties', 'Challenge anyone to a free friendly, or take on a bounty: beat the host and the prize is yours.'],
          ['users', 'Teams, 2v2 to 5v5', 'Build your squad for Call of Duty: Mobile, Free Fire, PUBG Mobile, Blood Strike, Mobile Legends and eFootball. Prizes split between the winners.'],
          ['target', 'Free-for-All rooms', 'Up to 8 players in one CODM room. First to the kill limit takes it all.'],
          ['shield', 'Fair, verified results', 'Our AI reads every result screenshot and checks both names. Disputes go to a real admin.'],
          ['bank', 'Fast payouts', 'Withdraw winnings to MTN MoMo, Telecel, AirtelTigo or any Nigerian bank.'],
        ].map(([i, t, d]) => html`<div class="lp-feature"><div class="icon-tile brand">${ic(i)}</div><h3>${t}</h3><p>${d}</p></div>`)}
      </div>
    </section>

    <section class="lp-section">
      <h2 class="lp-h2">How it works</h2>
      <ol class="lp-steps">
        <li><b>Join a cup or post a challenge</b><span>Pick your game and add your in-game name.</span></li>
        <li><b>Play in the game</b><span>Meet your opponent in a private room. The Room ID is shared in the app.</span></li>
        <li><b>Upload the result, get paid</b><span>Screenshot the final screen. Once it's verified, prizes land in your wallet.</span></li>
      </ol>
    </section>

    <section class="lp-section lp-split">
      <div class="lp-panel"><div class="icon-tile brand">${ic('sparkles')}</div><h3>Start free, go further as a member</h3>
        <p>Every player gets a free tournament entry each month. Members get more entries, early sign-up for the biggest cups, cashback and free withdrawals.</p></div>
      <div class="lp-panel"><div class="icon-tile">${ic('crown')}</div><h3>Host your own cup</h3>
        <p>Put up a prize pool, share the link and run your own tournament. Earn commission when the new players you bring become members.</p></div>
    </section>

    <section class="lp-section">
      <h2 class="lp-h2">Questions</h2>
      <div class="lp-faq">
        <details><summary>Does it cost anything to play?</summary><p>No. Creating an account, 1v1 friendlies and accepting challenges are free, and every player gets a free tournament entry each month. You never stake money against another player.</p></details>
        <details><summary>How do I get my winnings?</summary><p>Prizes go to your CrestArena wallet when a result is final. Withdraw to mobile money in Ghana or a bank account in Nigeria.</p></details>
        <details><summary>How do you stop cheating?</summary><p>Results need the final screenshot showing both players' names. Our AI checks it, the other player can dispute within 15 minutes, and an admin decides any dispute.</p></details>
        <details><summary>Who can join?</summary><p>Players aged 18 and over in Ghana and Nigeria.</p></details>
      </div>
    </section>

    <section class="lp-final">
      <h2 class="lp-h2">Your next win is one match away.</h2>
      <button class="btn primary lg" data-join type="button">Create free account</button>
      <button class="btn ghost" data-signin type="button">I already have an account</button>
    </section>

    <footer class="lp-foot">
      <nav><a href="/legal/terms.html">Terms</a><a href="/legal/privacy.html">Privacy</a><a href="/legal/responsible-gaming.html">Responsible gaming</a><a href="/legal/cookies.html">Cookies</a></nav>
      <p>18+ only · Play responsibly</p><p class="lp-legal">${PUBLISHER_NOTE}</p>
      <p class="lp-wc">by <span class="w">W</span><span class="c">ebCrest</span></p>
    </footer>
  </div>`);

  root.querySelectorAll('[data-join]').forEach((b) => b.addEventListener('click', (e) => { e.preventDefault(); toAuth('signup'); }));
  root.querySelectorAll('[data-signin]').forEach((b) => b.addEventListener('click', () => toAuth('signin')));
  root.querySelectorAll('[data-trailer]').forEach((b) => b.addEventListener('click', () => trailerSheet(b.dataset.trailer)));
  root.querySelector('a[href="#lp-cups"]').addEventListener('click', (e) => { e.preventDefault(); root.querySelector('#lp-cups').scrollIntoView({ behavior: 'smooth' }); });

  function toAuth(mode) {
    renderAuth(root, mode);
    window.scrollTo(0, 0);
    // A way back to the front page from the sign-in screen.
    const back = document.createElement('button');
    back.type = 'button'; back.className = 'lp-back'; back.innerHTML = String(html`${ic('chevronLeft')} What is CrestArena?`);
    back.onclick = () => { renderLanding(root); window.scrollTo(0, 0); };
    root.querySelector('.auth')?.prepend(back);
  }

  // Live tournaments (public, no sign-in).
  fetch(API_BASE + '/api/public/tournaments').then((r) => r.json()).then(({ tournaments = [], players = 0 }) => {
    const list = root.querySelector('#lp-cup-list');
    if (!list) return;
    if (players >= 200) root.querySelector('#lp-count').textContent = `${players.toLocaleString()} players`;
    list.innerHTML = tournaments.length ? String(html`${tournaments.slice(0, 8).map(cupCard)}`)
      : String(html`<div class="lp-empty">${ic('trophy')}<div><b>New cups every week.</b> Create your account to get a notification when the next one opens.</div></div>`);
    // Tapping a cup: after sign-up, that cup opens (not just Home).
    list.querySelectorAll('[data-join]').forEach((b) => b.addEventListener('click', () => {
      if (b.dataset.cup) { rememberNext('/tournaments/' + b.dataset.cup); setNextName(b.dataset.cupName); }
      toAuth('signup');
    }));
  }).catch(() => {
    const list = root.querySelector('#lp-cup-list');
    if (list) list.innerHTML = String(html`<div class="lp-empty">${ic('trophy')}<div><b>New cups every week.</b> Sign up to see them all.</div></div>`);
  });
}
