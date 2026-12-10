// Teams: make a saved team, invite players, accept invites, leave.
import { get, post, del } from '../api.js';
import { store, gameInfo } from '../store.js';
import { html, ic, avatar, sheet, sheetHead, busy, toast, empty, confirmSheet, focusOn } from '../ui.js';
import { hasGameProfile } from '../components.js';
import { gameIdSheet } from '../gameid.js';
import { forgetTeams, sizeLabel } from '../teams.js';

export default async function teamsPage(view, { query = {} } = {}) {
  let focused = false;
  async function draw() {
    let teams;
    try { ({ teams } = await get('/teams/mine')); } catch (e) {
      view.innerHTML = String(html`<div class="page">${empty('alert', "Couldn't load your teams", e.message)}</div>`); return;
    }
    forgetTeams();
    const uid = store.get().profile.id;
    const invites = teams.filter((t) => t.myStatus === 'invited');
    const mine = teams.filter((t) => t.myStatus === 'active');
    const teamGames = store.get().games.filter((g) => g.teamSizes?.length);
    view.innerHTML = String(html`<div class="page">
      <a href="/play" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Play</a>
      <div class="h1">Teams</div>
      <p class="muted small" style="margin-top:4px">Play ${teamGames.map((g) => `${g.short} ${g.teamSizes.map(sizeLabel).join('/')}`).join(' · ')}. One team per game. You can also use a quick team for a single match.</p>
      <button class="btn primary block" id="new-team" style="margin-top:16px">${ic('plus')} Make a team</button>

      ${invites.length ? html`<section class="section"><div class="section-head"><h2 class="h2">Invites</h2></div><div class="stack">${invites.map((t) => html`
        <div class="card highlight" id="team-${t.id}"><div class="row between" style="gap:10px"><div style="min-width:0"><div class="h3 ellipsis">${t.name} <span class="badge">${t.tag}</span></div>
          <div class="small muted">${t.gameName} · captain ${t.members.find((m) => m.captain)?.username || ''}</div></div></div>
          <div class="grid-2" style="margin-top:12px"><button class="btn secondary" data-decline="${t.id}">Decline</button><button class="btn primary" data-join="${t.id}" data-game="${t.game}">${ic('check')} Join</button></div></div>`)}</div></section>` : ''}

      <section class="section"><div class="section-head"><h2 class="h2">My teams</h2></div>
        ${mine.length ? html`<div class="stack">${mine.map((t) => teamCard(t, uid))}</div>`
          : html`<div class="card flat">${empty('users', 'No team yet', 'Make a team and invite your squad, or join one when a captain invites you.')}</div>`}
      </section></div>`);

    // A notification link (/teams?team=ID) opens on that team.
    if (query.team && !focused) { focused = true; focusOn(view.querySelector('#team-' + CSS.escape(query.team))); }
    view.querySelector('#new-team').onclick = () => createTeam(draw);
    view.querySelectorAll('[data-join]').forEach((b) => (b.onclick = () => {
      if (!hasGameProfile(b.dataset.game)) return gameIdSheet(b.dataset.game, draw);
      busy(b, async () => { await post(`/teams/${b.dataset.join}/respond`, { accept: true }); toast("You're in the team!"); draw(); });
    }));
    view.querySelectorAll('[data-decline]').forEach((b) => (b.onclick = () => busy(b, async () => { await post(`/teams/${b.dataset.decline}/respond`, { accept: false }); draw(); })));
    view.querySelectorAll('[data-invite]').forEach((b) => (b.onclick = () => invite(b.dataset.invite, draw)));
    view.querySelectorAll('[data-remove]').forEach((b) => (b.onclick = async () => {
      const [tid, mid, name] = b.dataset.remove.split('|');
      if (await confirmSheet({ title: `Remove ${name}?`, message: 'They can be invited again later.', confirm: 'Remove', danger: true }))
        busy(b, async () => { await del(`/teams/${tid}/members/${mid}`); draw(); });
    }));
    view.querySelectorAll('[data-leave]').forEach((b) => (b.onclick = async () => {
      const t = mine.find((x) => x.id === b.dataset.leave);
      const captain = t.captainId === uid;
      const others = t.members.filter((m) => m.status === 'active' && m.userId !== uid).length;
      const msg = captain ? (others ? 'The player who joined first becomes captain.' : 'You are the last player, so the team is deleted.') : 'You can be invited again later.';
      if (await confirmSheet({ title: `Leave ${t.name}?`, message: msg, confirm: 'Leave team', danger: true }))
        busy(b, async () => { await post(`/teams/${t.id}/leave`); toast('You left the team'); draw(); });
    }));
  }
  await draw();
}

function teamCard(t, uid) {
  const captain = t.captainId === uid;
  const active = t.members.filter((m) => m.status === 'active');
  const sizes = gameInfo(t.game).teamSizes || [];
  return html`<div class="card" id="team-${t.id}">
    <div class="row between" style="gap:10px"><div style="min-width:0"><div class="h2 ellipsis">${t.name}</div>
      <div class="small muted">${t.gameName} · ${active.length} player${active.length === 1 ? '' : 's'} · plays ${sizes.map(sizeLabel).join(', ')}</div></div>
      <span class="badge brand">${t.tag}</span></div>
    <div class="list" style="margin-top:12px">${t.members.map((m) => html`<div class="list-row"><span data-player="${m.userId === uid ? '' : m.userId}">${avatar(m.username, m.avatarUrl, 'sm')}</span>
      <div class="grow" style="min-width:0" data-player="${m.userId === uid ? '' : m.userId}"><div class="ellipsis">${m.userId === uid ? 'You' : m.username}${m.captain ? html` <span class="badge warn">${ic('crown')}Captain</span>` : ''}</div>
        <div class="tiny faint ellipsis">${m.status === 'invited' ? 'Invited, waiting' : m.gamertag || 'No game name yet'}</div></div>
      ${captain && !m.captain ? html`<button class="icon-btn" data-remove="${t.id}|${m.userId}|${m.username}" aria-label="Remove ${m.username}">${ic('x')}</button>` : ''}</div>`)}</div>
    <div class="grid-2" style="margin-top:12px">
      ${captain ? html`<button class="btn secondary" data-invite="${t.id}">${ic('plus')} Invite</button>` : html`<span></span>`}
      <button class="btn ghost" data-leave="${t.id}">Leave team</button></div>
    ${captain && active.length < Math.min(...sizes, 9) ? html`<p class="hint">Invite at least ${Math.min(...sizes) - active.length} more to play a ${sizeLabel(Math.min(...sizes))} as this team.</p>` : ''}
  </div>`;
}

function createTeam(done) {
  const games = store.get().games.filter((g) => g.teamSizes?.length);
  let game = games[0]?.id;
  sheet(String(html`${sheetHead('Make a team', "You're the captain. Invite players next.")}
    <form id="ct">
      <div class="field"><span class="label">Game</span><div class="chips" style="flex-wrap:wrap">${games.map((g) => html`<button type="button" class="chip ${g.id === game ? 'active' : ''}" data-g="${g.id}">${g.short} · ${g.teamSizes.map(sizeLabel).join('/')}</button>`)}</div></div>
      <label class="field"><span class="label">Team name</span><input class="input" name="name" required minlength="3" maxlength="24" placeholder="e.g. Accra Snipers"></label>
      <label class="field"><span class="label">Tag (2 to 5 letters)</span><input class="input" name="tag" required minlength="2" maxlength="5" autocapitalize="characters" placeholder="e.g. ACS"></label>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Make team</button></div></form>`), {
    label: 'Make a team',
    onMount(root, close) {
      root.querySelectorAll('[data-g]').forEach((b) => (b.onclick = () => { game = b.dataset.g; root.querySelectorAll('[data-g]').forEach((x) => x.classList.toggle('active', x === b)); }));
      const f = root.querySelector('#ct');
      f.onsubmit = (e) => {
        e.preventDefault();
        if (!hasGameProfile(game)) { close(); return gameIdSheet(game, () => createTeam(done)); }
        busy(f.querySelector('[type=submit]'), async () => {
          await post('/teams', { name: f.name.value, tag: f.tag.value, game });
          close(); toast('Team made. Now invite your players.'); done();
        });
      };
    },
  });
}

function invite(teamId, done) {
  sheet(String(html`${sheetHead('Invite a player', 'They get a notification and accept in Teams')}
    <form id="inv"><label class="field"><span class="label">Their CrestArena username</span><input class="input" name="who" required autocomplete="off" autocapitalize="none" spellcheck="false"></label>
    <div class="sheet-actions"><button class="btn primary block" type="submit">Send invite</button></div></form>`), {
    label: 'Invite',
    onMount(root, close) {
      const f = root.querySelector('#inv');
      f.onsubmit = (e) => { e.preventDefault(); busy(f.querySelector('[type=submit]'), async () => { await post(`/teams/${teamId}/invite`, { who: f.who.value }); close(); toast('Invite sent'); done(); }); };
    },
  });
}
