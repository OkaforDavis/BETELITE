// Game themes: official store icon and artwork, accent colour, what can be
// played on CrestArena, and the official trailer (YouTube, loaded only on tap).
// Game names, logos and images belong to their publishers.
import { html, ic, sheet, sheetHead } from './ui.js';

export const GAMES = {
  fc_mobile: { name: 'EA SPORTS FC Mobile', short: 'FC Mobile', genre: 'Football', publisher: 'EA', color: '#19e68c',
    modes: ['1v1', 'Bounties', 'Cups'], video: { id: 'EhVld3P43OI' } },
  efootball: { name: 'eFootball', short: 'eFootball', genre: 'Football', publisher: 'Konami', color: '#4c6bff',
    modes: ['1v1', '2v2 co-op', 'Cups'], video: { list: 'UUQdSC4folRoUuPC3iiRkfFQ' } },
  dls: { name: 'Dream League Soccer', short: 'DLS', genre: 'Football', publisher: 'First Touch Games', color: '#f5c400',
    modes: ['1v1', 'Bounties', 'Cups'], video: { id: 'HLXMJHvsDKw' } },
  codm: { name: 'Call of Duty: Mobile', short: 'CODM', genre: 'Shooter', publisher: 'Activision', color: '#f2a900',
    modes: ['1v1', '2v2 · 3v3 · 5v5', 'Free for All', 'Cups'], video: { id: 'h4sFj-KfvVc' } },
  free_fire: { name: 'Free Fire', short: 'Free Fire', genre: 'Battle royale', publisher: 'Garena', color: '#ff6a1a',
    modes: ['1v1', '2v2 · 4v4', 'Cups'], video: { list: 'UU1ZPgKGxaT5P7QKN_bk9xkw' } },
};
export const ORDER = ['fc_mobile', 'efootball', 'dls', 'codm', 'free_fire'];
export const gameIcon = (id) => (GAMES[id] ? `/games/${id}-icon.webp` : '');
export const gameArt = (id) => (GAMES[id] ? `/games/${id}.webp` : '');
export const PUBLISHER_NOTE = 'Game names, logos and images belong to EA, Konami, First Touch Games, Activision and Garena. CrestArena is not affiliated with them.';

// Big themed card (landing page).
export function gameCard(id) {
  const g = GAMES[id];
  return html`<article class="gcard" style="--gc:${g.color}">
    <img class="gcard-art" src="${gameArt(id)}" alt="" loading="lazy" decoding="async">
    <div class="gcard-shade"></div>
    <div class="gcard-body">
      <div class="row" style="gap:10px"><img class="gcard-icon" src="${gameIcon(id)}" alt="${g.name} icon" width="44" height="44" loading="lazy">
        <div style="min-width:0"><h3 class="gcard-name">${g.name}</h3><div class="gcard-genre">${g.genre}</div></div></div>
      <div class="gcard-modes">${g.modes.map((m) => html`<span>${m}</span>`)}</div>
      <div class="gcard-actions"><button class="btn primary sm" type="button" data-join>Play</button>
        <button class="btn sm gcard-play" type="button" data-trailer="${id}">${ic('tv')} Trailer</button></div>
    </div></article>`;
}

// The official trailer in a sheet (YouTube's privacy-friendly player).
export function trailerSheet(id) {
  const g = GAMES[id];
  if (!g) return;
  const v = g.video;
  const src = v.id ? `https://www.youtube-nocookie.com/embed/${v.id}?autoplay=1&rel=0&playsinline=1`
    : `https://www.youtube-nocookie.com/embed/videoseries?list=${v.list}&autoplay=1&rel=0&playsinline=1`;
  sheet(String(html`${sheetHead(g.name, v.id ? 'Official trailer' : 'Latest from the official channel')}
    <div class="video-frame"><iframe src="${src}" title="${g.name} trailer" allow="autoplay; encrypted-media; picture-in-picture; fullscreen" allowfullscreen referrerpolicy="strict-origin-when-cross-origin"></iframe></div>
    <p class="tiny faint" style="margin-top:10px">Video from ${g.publisher}'s official YouTube channel.</p>`), { label: `${g.name} trailer` });
}
