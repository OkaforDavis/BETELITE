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
    modes: ['1v1', '2v2 · 4v4', 'Battle Royale rooms', 'Cups'], video: { list: 'UU1ZPgKGxaT5P7QKN_bk9xkw' } },
  pubg: { name: 'PUBG MOBILE', short: 'PUBG Mobile', genre: 'Battle royale', publisher: 'KRAFTON / Level Infinite', color: '#f7b500',
    modes: ['1v1 TDM', '2v2 · 4v4', 'Battle Royale rooms', 'Cups'], video: { list: 'UUKuBf7CRNf4OYoDyTtAL5fg' } },
  mlbb: { name: 'Mobile Legends: Bang Bang', short: 'MLBB', genre: 'MOBA', publisher: 'Moonton', color: '#3aa0ff',
    modes: ['1v1 duel', '5v5', 'Leagues', 'Cups'], video: { list: 'UUqmld-BIYME2i_ooRTo1EOg' } },
  blood_strike: { name: 'Blood Strike', short: 'Blood Strike', genre: 'Shooter', publisher: 'NetEase Games', color: '#e5232e',
    modes: ['1v1 Squad Fight', '2v2 · 4v4', 'Battle Royale rooms', 'Cups'], video: { list: 'UUYUfSnqcySlA8BIx0SN-aBA' } },
};

// Cup formats in each game's own words: [id, label, hint]. Must match the
// formats the server allows for the game (services/games.go).
const FOOTBALL_FORMATS = [
  ['knockout', 'Knockout cup', "Lose once and you're out. Draws go to extra time and penalties. The semi-final losers play for 3rd place."],
  ['league', 'League', 'Everyone plays everyone once, like a real league: 3 points for a win, 1 for a draw. Best for small groups.'],
  ['swiss', 'Points table', 'Everyone plays every round against players on similar points. Top of the table wins.'],
];
const CUP_FORMATS = {
  fc_mobile: FOOTBALL_FORMATS,
  efootball: FOOTBALL_FORMATS,
  dls: FOOTBALL_FORMATS,
  codm: [
    ['knockout', 'Bracket', "Head-to-head in the mode you pick below (Gunfight, Search & Destroy, Hardpoint…). Lose once and you're out. The semi-final losers play for 3rd."],
    ['swiss', 'Swiss rounds', 'Like pro CODM events: everyone plays every round against players with the same record. Most wins takes the cup.'],
    ['ffa', 'Free-for-All lobby', 'Everyone in one private room (up to 8). You post the Room ID at start time and enter each player\'s kills from the final scoreboard. Most kills wins.'],
  ],
  pubg: [
    ['knockout', 'Bracket', "Head-to-head in Team Deathmatch (1v1, 2v2 or 4v4). Lose once and you're out. The semi-final losers play for 3rd."],
    ['swiss', 'Swiss rounds', 'Everyone plays every round against players with the same record. Most wins takes the cup.'],
    ['ffa', 'Battle Royale', 'Everyone drops into one Classic custom room (up to 20). You post the Room ID at start time, then enter each player\'s points (kills + Chicken Dinner bonus). Most points wins.'],
  ],
  mlbb: [
    ['knockout', 'Bracket', "1v1 duels or 5v5 matches. Lose once and you're out. The semi-final losers play for 3rd."],
    ['league', 'League', 'Everyone plays everyone once, like MPL: a win is 1 point. Top of the table wins. Best for small groups.'],
    ['swiss', 'Swiss rounds', 'Everyone plays every round against players with the same record. Most wins takes the cup.'],
  ],
  blood_strike: [
    ['knockout', 'Bracket', "Head-to-head in Squad Fight or Weapon Master (1v1, 2v2 or 4v4). Lose once and you're out. The semi-final losers play for 3rd."],
    ['swiss', 'Swiss rounds', 'Everyone plays every round against players with the same record. Most wins takes the cup.'],
    ['ffa', 'Battle Royale', 'Everyone drops into one custom room (up to 20). You post the Room ID at start time, then enter each player\'s points (kills + placement). Most points wins.'],
  ],
  free_fire: [
    ['knockout', 'Bracket', "Head-to-head in Lone Wolf or Clash Squad. Lose once and you're out. The semi-final losers play for 3rd."],
    ['swiss', 'Swiss rounds', 'Everyone plays every round against players with the same record. Most wins takes the cup.'],
    ['ffa', 'Battle Royale', 'Everyone drops into one custom room (up to 20). You post the Room ID at start time, then enter each player\'s points (kills + Booyah bonus). Most points wins.'],
  ],
};
const DEFAULT_LABELS = { knockout: 'Knockout', league: 'League', swiss: 'Points', ffa: 'Free for All' };
export const cupFormats = (game) => CUP_FORMATS[game] || FOOTBALL_FORMATS;
export const formatLabel = (game, format) => (CUP_FORMATS[game] || []).find((f) => f[0] === format)?.[1] || DEFAULT_LABELS[format] || 'Cup';
// Player counts a Free-for-All room of this game can take.
export const ffaSizes = (game) => (['free_fire', 'pubg', 'blood_strike'].includes(game) ? [4, 6, 8, 10, 12, 16, 20] : [2, 3, 4, 5, 6, 7, 8]);
export const ORDER = ['fc_mobile', 'efootball', 'dls', 'codm', 'free_fire', 'pubg', 'mlbb', 'blood_strike'];
export const gameIcon = (id) => (GAMES[id] ? `/games/${id}-icon.webp` : '');
export const gameArt = (id) => (GAMES[id] ? `/games/${id}.webp` : '');
export const PUBLISHER_NOTE = 'Game names, logos and images belong to EA, Konami, First Touch Games, Activision, Garena, KRAFTON, Tencent, Moonton and NetEase. CrestArena is not affiliated with them.';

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
