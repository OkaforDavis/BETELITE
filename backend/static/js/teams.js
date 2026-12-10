// Team line-ups for 2v2 to 5v5 matches: pick players from your saved team, or
// type the usernames of a quick team for this match only.
import { get } from './api.js';
import { store, gameInfo } from './store.js';
import { html, ic, avatar, sheet, sheetHead, toast } from './ui.js';

let cache = null;
export async function myTeams(fresh = false) {
  if (!cache || fresh) cache = get('/teams/mine').then((r) => r.teams).catch(() => []);
  return cache;
}
export const forgetTeams = () => { cache = null; };

export const sizesFor = (game) => (store.get().teamsEnabled === false ? [] : gameInfo(game)?.teamSizes || []);
export const sizeLabel = (n) => (n > 1 ? `${n}v${n}` : '1v1');

// A saved team I captain for this game (with enough active players), or null.
export function captainTeam(teams, game) {
  const uid = store.get().profile.id;
  return teams.find((t) => t.game === game && t.captainId === uid) || null;
}

// The picker form part. teams = myTeams(); size > 1.
export function lineupPicker(game, size, teams) {
  const uid = store.get().profile.id;
  const team = captainTeam(teams, game);
  const active = team ? team.members.filter((m) => m.status === 'active') : [];
  const canUseTeam = active.length >= size;
  return html`<div class="lineup-pick" data-size="${size}">
    <div class="seg" style="margin-top:6px">
      <button type="button" data-lmode="team" class="${canUseTeam ? 'active' : ''}" ${canUseTeam ? '' : 'disabled'}>${ic('users')} ${team ? team.name : 'My team'}</button>
      <button type="button" data-lmode="quick" class="${canUseTeam ? '' : 'active'}">${ic('plus')} Quick team</button></div>
    <div data-lpane="team" ${canUseTeam ? '' : 'hidden'}>
      <p class="hint">Pick ${size} players (you're in).</p>
      <div class="list">${active.map((m) => html`<label class="list-row" style="cursor:pointer">
        <input type="checkbox" name="lu" value="${m.userId}" ${m.userId === uid ? 'checked disabled' : ''} style="width:20px;height:20px;flex:none;accent-color:var(--brand)">
        ${avatar(m.username, m.avatarUrl, 'sm')}<div class="grow" style="min-width:0"><div class="ellipsis">${m.userId === uid ? 'You' : m.username}${m.captain ? ' (C)' : ''}</div><div class="tiny faint ellipsis">${m.gamertag}</div></div></label>`)}</div></div>
    <div data-lpane="quick" ${canUseTeam ? 'hidden' : ''}>
      <p class="hint">${team ? '' : html`No saved team for this game yet. <a href="/teams">Make one</a> or `}type your teammates' CrestArena usernames for this match.</p>
      ${Array.from({ length: size - 1 }, (_, i) => html`<input class="input" name="qu" placeholder="Teammate ${i + 1} username" autocomplete="off" autocapitalize="none" spellcheck="false" style="margin-top:8px">`)}
    </div></div>`;
}

// Wires the picker; returns read() → { teamId, lineup } or throws a friendly error.
export function bindLineupPicker(root, game, teams) {
  const box = root.querySelector('.lineup-pick');
  if (!box) return () => ({ teamId: '', lineup: [] });
  const size = +box.dataset.size;
  let mode = box.querySelector('[data-lmode].active')?.dataset.lmode || 'quick';
  box.querySelectorAll('[data-lmode]').forEach((b) => b.addEventListener('click', () => {
    mode = b.dataset.lmode;
    box.querySelectorAll('[data-lmode]').forEach((x) => x.classList.toggle('active', x === b));
    box.querySelectorAll('[data-lpane]').forEach((p) => { p.hidden = p.dataset.lpane !== mode; });
  }));
  // Saved team: stop at the line-up size.
  box.querySelectorAll('[name=lu]').forEach((c) => c.addEventListener('change', () => {
    const n = box.querySelectorAll('[name=lu]:checked').length;
    if (n > size) { c.checked = false; toast(`Pick ${size} players`, 'info'); }
  }));
  return () => {
    const uid = store.get().profile.id;
    if (mode === 'team') {
      const picked = [...box.querySelectorAll('[name=lu]:checked')].map((x) => x.value).filter((v) => v !== uid);
      if (picked.length !== size - 1) throw new Error(`Pick ${size} players including you`);
      return { teamId: captainTeam(teams, game)?.id || '', lineup: picked };
    }
    const names = [...box.querySelectorAll('[name=qu]')].map((x) => x.value.trim()).filter(Boolean);
    if (names.length !== size - 1) throw new Error(`Type ${size - 1} teammate username${size > 2 ? 's' : ''}`);
    return { teamId: '', lineup: names };
  };
}

// For accepting a team challenge: a sheet that returns { teamId, lineup } or null.
export async function lineupSheet({ game, size, title, sub, confirm = 'Accept' }) {
  const teams = await myTeams(true);
  return new Promise((resolve) => {
    let done = false;
    sheet(String(html`${sheetHead(title, sub)}
      <form id="lu-form">${lineupPicker(game, size, teams)}
        <div class="notice" style="margin-top:12px">${ic('info')}<div class="small">Everyone in your line-up must have saved their ${gameInfo(game).short || ''} name, and can't be in another match.</div></div>
        <div class="sheet-actions"><button class="btn primary block" type="submit">${confirm}</button></div></form>`), {
      label: title,
      onMount(root, close) {
        const read = bindLineupPicker(root, game, teams);
        root.querySelector('#lu-form').onsubmit = (e) => {
          e.preventDefault();
          try { const v = read(); done = true; close(); resolve(v); } catch (err) { toast(err.message, 'err'); }
        };
      },
      onClose() { if (!done) resolve(null); },
    });
  });
}

// Line-ups on the match page.
export function lineupsBlock(m, uid) {
  if (!(m.teamSize > 1)) return '';
  const side = (name, list, captain) => html`<div class="lineup-col"><div class="tiny faint ellipsis">${name}</div>
    ${(list || []).map((p) => html`<div class="row" style="gap:6px;margin-top:6px;min-width:0" data-player="${p.userId === uid ? '' : p.userId}">${avatar(p.username, p.avatarUrl, 'xs')}
      <div style="min-width:0"><div class="small ellipsis">${p.userId === uid ? 'You' : p.username}${p.userId === captain ? ' (C)' : ''}</div><div class="tiny faint ellipsis">${p.gamertag}</div></div></div>`)}</div>`;
  return html`<div class="lineups">${side(m.homeTeam || 'Home', m.homeLineup, m.homeId)}${side(m.awayTeam || 'Away', m.awayLineup, m.awayId)}</div>`;
}
