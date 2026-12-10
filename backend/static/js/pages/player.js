// A player's public profile: tap anyone's name or photo anywhere in the app.
import { get } from '../api.js';
import { gameName } from '../store.js';
import { html, ic, avatar, timeAgo, shareLink } from '../ui.js';
import { navigate } from '../router.js';
import { tierBadge } from '../components.js';
import { dmButton } from '../social.js';

const FLAGS = { NG: '🇳🇬', GH: '🇬🇭' };
const place = (n) => (n === 1 ? '🥇 Winner' : n === 2 ? '🥈 2nd' : n === 3 ? '🥉 3rd' : n ? '#' + n : '');

export default async function player(view, { id }) {
  const { player: p, me } = await get('/players/' + encodeURIComponent(id));
  if (me) return navigate('/profile', { replace: true });
  const rate = p.stats.played ? Math.round((p.stats.won / p.stats.played) * 100) : 0;
  view.innerHTML = String(html`<div class="page">
    <button class="row small muted link-btn" id="pl-back" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Back</button>
    <div class="card pad-lg">
      <div class="row" style="gap:14px;align-items:center">${avatar(p.username, p.avatarUrl, 'lg')}
        <div class="grow" style="min-width:0">
          <div class="h1 ellipsis">${p.username}</div>
          <div class="row" style="gap:6px;margin-top:6px;flex-wrap:wrap">
            ${p.online ? html`<span class="badge brand"><i class="live-dot on"></i>Online now</span>` : p.lastSeenAt ? html`<span class="badge">Seen ${timeAgo(p.lastSeenAt)}</span>` : ''}
            ${p.country ? html`<span class="badge">${FLAGS[p.country] || ''} ${p.country}</span>` : ''}
            ${p.tier ? tierBadge(p.tier) : ''}
          </div>
          <div class="tiny faint" style="margin-top:6px">Joined ${new Date(p.joinedAt).toLocaleDateString(undefined, { month: 'short', year: 'numeric' })}</div>
        </div></div>
      <div class="grid-3" style="margin-top:16px">
        <div class="stat"><div class="v num">${p.stats.played}</div><div class="k">Matches</div></div>
        <div class="stat"><div class="v num">${rate}%</div><div class="k">Win rate</div></div>
        <div class="stat"><div class="v num">${p.stats.cupsWon}</div><div class="k">Cups won</div></div>
      </div>
      <div class="row" style="gap:8px;margin-top:14px;flex-wrap:wrap">
        ${dmButton(p.id)}
        <button class="btn ghost sm" id="pl-share">${ic('share')} Share</button>
      </div>
    </div>

    <section class="section"><div class="section-head"><h2 class="h2">Games</h2></div>
      <div class="list">${p.games.length ? p.games.map((g) => html`<div class="list-row"><div class="grow"><div class="h3">${gameName(g.game)}</div><div class="small muted">${g.gamertag}</div></div></div>`)
        : html`<div class="list-row muted small">No games added yet</div>`}</div></section>

    <section class="section"><div class="section-head"><h2 class="h2">Recent matches</h2></div>
      <div class="list">${p.matches.length ? p.matches.map((m) => html`<a class="list-row" href="/match/${m.id}" style="color:inherit;gap:10px">
          ${avatar(m.opponentName, m.opponentAvatar, 'sm')}
          <div class="grow" style="min-width:0"><div class="small ellipsis">vs <b>${m.opponentName || 'Player'}</b></div>
            <div class="tiny faint ellipsis">${gameName(m.game)} · ${m.tournamentName || '1v1'} · ${timeAgo(m.at)}</div></div>
          <div style="text-align:right"><b class="num">${m.mine ?? '–'}–${m.theirs ?? '–'}</b>
            <div class="tiny ${m.result === 'won' ? 'brand-text' : m.result === 'lost' ? 'danger-text' : 'muted'}">${m.result === 'won' ? 'Won' : m.result === 'lost' ? 'Lost' : 'Draw'}</div></div></a>`)
        : html`<div class="list-row muted small">No finished matches yet</div>`}</div></section>

    ${p.cups.length ? html`<section class="section"><div class="section-head"><h2 class="h2">Cups</h2></div>
      <div class="list">${p.cups.map((c) => html`<a class="list-row" href="/tournaments/${c.id}" style="color:inherit">
        <div class="grow" style="min-width:0"><div class="small ellipsis">${c.name}</div><div class="tiny faint">${gameName(c.game)}</div></div>
        <span class="small ${c.position && c.position <= 3 ? 'brand-text' : 'muted'}">${place(c.position) || c.status}</span></a>`)}</div></section>` : ''}
  </div>`);

  view.querySelector('#pl-back').onclick = () => (history.length > 1 ? history.back() : navigate('/'));
  view.querySelector('#pl-share').onclick = () => shareLink({ title: p.username + ' on CrestArena', text: `Check out ${p.username} on CrestArena`, url: location.origin + '/players/' + p.id });
}
