import { get, post, api, upload } from '../api.js';
import { store, gameInfo, resultScreen, can } from '../store.js';
import { html, ic, avatar, money, skeleton, empty, busy, toast, confirmSheet, shareLink, sheet, sheetHead, copyText, timeLeft, timeAgo } from '../ui.js';
import { matchRow, hasGameProfile, formatBadge, tournamentPrizes, tierBadge } from '../components.js';
import { gameIdSheet } from '../gameid.js';
import { needsConsent, consentGate } from '../consent.js';
import { navigate } from '../router.js';
import { tipButton, bindTipButtons } from '../tips.js';
import { sponsorCard, bindSponsor } from '../sponsors.js';
import { refreshProfile, refreshCurrent } from '../app.js';
import { settingsBox } from '../roomsettings.js';
import { gameIcon, gameArt } from '../gamebrand.js';
import { shrinkScreenshot } from './match.js';
import { mountCupChat, dotAvatar, onlineDots } from '../social.js';

const when = (iso) => new Date(iso).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });

const ordinal = (n) => n + ({ 1: 'st', 2: 'nd', 3: 'rd' }[n] || 'th');

export default async function tournamentPage(view, { id, query = {} }) {
  let tab = query.tab === 'chat' ? 'chat' : 'overview';
  let data;
  // The router already shows this page's skeleton.

  async function load() {
    try { data = await get('/tournaments/' + encodeURIComponent(id)); }
    catch (e) {
      view.innerHTML = String(html`<div class="page">${empty('alert', e.status === 404 ? 'Tournament not found' : "Couldn't load this tournament", e.message,
        html`<div class="row" style="gap:8px;justify-content:center"><a class="btn secondary" href="/tournaments">${ic('chevronLeft')} Tournaments</a>${e.status === 404 ? '' : html`<button class="btn primary" data-retry>${ic('refresh')} Try again</button>`}</div>`)}</div>`);
      view.querySelector('[data-retry]')?.addEventListener('click', load);
      return;
    }
    draw();
  }

  function draw() {
    const { tournament: t, standings, matches, sponsor } = data;
    const uid = store.get().profile.id;
    const myCaptain = t.teams?.myTeam || uid; // team cups: my team plays under its captain
    const myMatch = matches.find((m) => (m.homeId === myCaptain || m.awayId === myCaptain) && ['ready', 'submitted', 'disputed', 'review'].includes(m.status));
    const pct = Math.round((t.playerCount / t.maxPlayers) * 100);
    const ffa = t.format === 'ffa';
    const second = t.format === 'knockout' ? 'bracket' : 'table';
    const startsAt = t.startsAt && (ffa || t.status === 'open') ? new Date(t.startsAt) : null;
    const prizes = tournamentPrizes(t);
    const membersUntil = t.membersOnlyUntil && new Date(t.membersOnlyUntil) > new Date() ? new Date(t.membersOnlyUntil) : null;
    const roundLabel = t.totalRounds ? `Round ${t.currentRound} of ${t.totalRounds}` : `Round ${t.currentRound}`;
    const isHost = !!t.hostId && t.hostId === uid;
    const canEdit = (isHost || can('cups')) && ['open', 'active'].includes(t.status);
    const chatOK = t.joined || isHost || can('cups'); // cup chat room: players, host, admins
    const fillBy = t.fillDeadline && t.status === 'open' ? new Date(t.fillDeadline) : null;

    view.innerHTML = String(html`<div class="page">
      <a href="/tournaments" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Tournaments</a>
      <div class="card pad-lg">
        ${t.coverUrl ? html`<div class="cup-cover"><img src="${t.coverUrl}" alt="${t.name}"></div>`
          : gameArt(t.game) ? html`<div class="cup-cover game-cover"><img src="${gameArt(t.game)}" alt=""><img class="game-cover-ico" src="${gameIcon(t.game)}" alt=""></div>` : ''}
        <div class="row" style="gap:8px">
          ${formatBadge(t)}
          <span class="badge">${t.gameName}</span>
          ${t.hostId ? html`<span class="badge info">${ic('users')}Hosted by ${isHost ? 'you' : html`<span data-player="${t.hostId}" style="text-decoration:underline">${t.hostName}</span>`}</span>` : ''}
          ${t.membersOnly ? html`<span class="badge tier-pro">${ic('sparkles')}Members only</span>` : ''}
          ${t.status === 'active' ? html`<span class="badge live info">${ffa ? (t.room ? 'Room open' : 'Starting') : roundLabel}</span>` : ''}
          ${t.status === 'finished' ? html`<span class="badge">Finished</span>` : ''}
        </div>
        <div class="row between" style="margin-top:12px;gap:8px;align-items:flex-start"><div class="h1">${t.name}</div>
          ${canEdit ? html`<span class="row" style="gap:6px"><button class="btn ghost sm" id="roster-btn">${ic('users')} Players</button><button class="btn ghost sm" id="edit-cup">${ic('edit')} Edit</button></span>` : ''}</div>
        ${t.description ? html`<p class="small muted" style="margin-top:8px;white-space:pre-line">${t.description}</p>` : ''}
        ${startsAt && t.status !== 'finished' ? html`<div class="notice ${startsAt > new Date() ? '' : 'warn'}" style="margin-top:12px">${ic('clock')}<div class="small"><b>${when(t.startsAt)}</b>${startsAt > new Date()
          ? html` · starts in <b class="num" data-countdown="${t.startsAt}">${timeLeft(t.startsAt)}</b>` : !ffa ? ' · starting soon' : t.room ? ' · the room is open' : ' · waiting for the host to post the room'}</div></div>` : ''}
        ${t.settings ? html`<div style="margin-top:12px">${settingsBox(t.game, t.settings, { title: ffa ? 'Room settings' : 'Match settings' })}</div>` : ''}
        <div class="grid-3" style="margin-top:18px">
          <div class="stat"><div class="v num">${t.entryFee ? money(t.entryFee, t.currency) : t.membersOnly ? 'Members' : t.hostId ? 'Free' : '1 entry'}</div><div class="k">Entry</div></div>
          <div class="stat"><div class="v num brand-text">${money(prizes.list[0] || 0, prizes.cur)}</div><div class="k">${t.teamSize ? '1st, each player' : '1st prize'}</div></div>
          <div class="stat"><div class="v num">${t.playerCount}/${t.maxPlayers}</div><div class="k">${t.teamSize ? `Teams of ${t.teamSize}` : 'Players'}</div></div>
        </div>
        ${t.status === 'open' ? html`
          <div class="progress" style="margin-top:16px"><span style="width:${pct}%"></span></div>
          <div class="small muted" style="margin-top:8px">${t.maxPlayers - t.playerCount} ${t.teamSize ? 'team ' : ''}spots left${t.teamSize ? '' : t.freeSeats != null ? html` · free spots ${Math.max(t.freeSeats - t.freeTaken, 0)} of ${t.freeSeats}` : ''} · ${ffa ? 'one room, everyone plays at once' : t.startsAt ? 'starts at the set time' : 'starts automatically when full'}${t.waitlistCount ? ` · ${t.waitlistCount} on the waitlist` : ''}${fillBy ? html` · fills by ${fillBy.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })} or it's cancelled` : ''}</div>
          ${isHost ? html`<div class="notice" style="margin-top:12px">${ic('info')}<div class="small"><b>You're hosting.</b> Prize pool ${money(t.hostPool, t.currency)}${t.hostFee ? ` + ${money(t.hostFee, t.currency)} fee` : ' · no fee (Elite)'}. ${t.coverUrl ? '' : 'Tap Edit to add a cover picture. '}Share the link to fill it up. New players who join and get their first membership earn you a commission.</div></div>` : ''}
          ${membersUntil && !t.joined ? html`<div class="notice brand" style="margin-top:12px">${ic('sparkles')}<div class="small"><b>${t.earlyTier === 'elite' ? 'Elite' : 'Members'}' early sign-up</b> until ${membersUntil.toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}. Then it opens to everyone.</div></div>` : ''}
          ${checkinBox(t)}
          <div style="margin-top:16px">${t.waitlistPos
            ? html`<div class="notice">${ic('clock')}<div><b>You're #${t.waitlistPos} on the waitlist</b><div class="small">If a spot opens${t.checkin ? ' (or someone misses the check-in)' : ''}, you get it and we'll tell you.</div></div></div>
                <button class="btn ghost block" id="leave-wait" style="margin-top:8px">Leave the waitlist</button>`
            : t.joined
            ? html`<div class="notice brand">${ic('checkCircle')}<div><b>${t.teamSize ? teamStatus(t) : "You're registered"}</b><div class="small">${ffa ? "At start time the host posts the Room ID here and you'll get a loud alert." : "We'll notify you when it starts."}</div></div></div>
                ${t.teamSize && t.teams?.myTeam && !t.teams.captain && !myMix(t) ? html`<p class="tiny faint center" style="margin-top:8px">To leave, ask your captain to withdraw the team.</p>`
                  : html`<button class="btn ghost block" id="leave" style="margin-top:8px">${t.teams?.captain && !myMix(t) ? 'Withdraw my team' : 'Leave tournament'}${t.entryFee ? ' (refund)' : ''}</button>`}`
            : t.canWaitlist ? html`<button class="btn primary block" id="join">${ic('clock')} Join the waitlist</button>
                <p class="tiny faint center" style="margin-top:6px">It's full. If someone leaves or doesn't show, the next in line gets the spot.</p>`
            : html`<button class="btn primary block" id="join">${ic('trophy')} Join${t.entryFee ? ' for ' + money(t.entryFee, t.currency) : t.membersOnly ? ' (members)' : t.hostId ? ' free' : ' (uses 1 entry)'}</button>
                ${t.entryFee || t.hostId ? '' : html`<a class="small muted row" href="/membership" style="gap:4px;margin-top:10px;justify-content:center">${ic('sparkles')}Entries and plans</a>`}`}
            <button class="btn secondary block" id="share" style="margin-top:8px">${ic('share')} ${isHost ? 'Share your cup' : 'Share with friends'}</button>
            ${isHost ? html`<button class="btn ghost block" id="cancel-cup" style="margin-top:8px">Cancel my cup (full refund)</button>` : ''}</div>` : ''}
      </div>

      ${ffa ? ffaSection(t) : ''}
      ${t.teamSize ? teamsSection(t, uid) : ''}

      ${sponsorCard(sponsor, { isHost: isHost || can('cups'), open: ['open', 'active'].includes(t.status) })}

      ${t.hostId && !isHost ? html`<div class="card row" style="margin-top:12px;gap:12px"><div class="icon-tile">${ic('coins')}</div>
        <div class="grow"><div class="h3">Enjoying ${t.hostName}'s cup?</div><div class="small muted">Send a free tip. The host gets all of it.</div></div>
        ${tipButton({ to: t.hostId, name: t.hostName, context: 'tournament', refId: t.id, role: 'host', label: 'Tip host' })}</div>` : ''}

      ${myMatch ? html`<a class="notice brand" href="/match/${myMatch.id}" style="margin-top:16px;color:inherit">${ic('gamepad')}<div class="grow"><b>Your Round ${myMatch.round} match is ready</b>
        <div class="small">vs ${myMatch.homeId === uid ? myMatch.awayName : myMatch.homeName} · tap to play & upload the result</div></div>${ic('chevronRight')}</a>` : ''}

      <div class="seg" style="margin-top:20px" role="tablist">
        <button role="tab" data-tab="overview">Overview</button>
        <button role="tab" data-tab="${second}">${ffa ? 'Players' : second === 'table' ? 'Table' : 'Bracket'}</button>
        ${ffa ? '' : html`<button role="tab" data-tab="matches">Matches</button>`}
        ${chatOK ? html`<button role="tab" data-tab="chat">Chat</button>` : ''}
      </div>
      <div id="tab-body" style="margin-top:16px"></div>
    </div>`);

    view.querySelectorAll('[data-tab]').forEach((b) => (b.onclick = () => { tab = b.dataset.tab; drawTab(); }));
    view.querySelector('#join')?.addEventListener('click', (e) => join(t, e.currentTarget));
    view.querySelector('#share')?.addEventListener('click', () => {
      const top = prizes.list[0];
      shareLink({
        title: t.name,
        text: `Join "${t.name}" on CrestArena: ${t.gameName}, ${t.maxPlayers} players${top ? `, ${money(top, prizes.cur)} for 1st` : ''}. ${t.membersOnly ? 'For members.' : 'Free to join.'}`,
        url: `${location.origin}/tournaments/${t.id}`,
      });
    });
    view.querySelector('#edit-cup')?.addEventListener('click', () => editCup(t, load));
    view.querySelector('#roster-btn')?.addEventListener('click', () => rosterSheet(t, load));
    view.querySelector('#checkin')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
      await post(`/tournaments/${t.id}/checkin`); toast("You're checked in. Good luck!"); load();
    }));
    view.querySelector('#leave-wait')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
      await post(`/tournaments/${t.id}/waitlist/leave`); toast('You left the waitlist', 'info'); load();
    }));
    view.querySelector('#cancel-cup')?.addEventListener('click', async (e) => {
      if (!(await confirmSheet({ title: 'Cancel your cup?', message: 'Everyone who joined is told, and the prize pool and hosting fee go back to your wallet.', confirm: 'Cancel cup', danger: true }))) return;
      busy(e.currentTarget, async () => { await post(`/tournaments/${t.id}/cancel`); toast('Cup cancelled and refunded'); refreshProfile(); navigate('/tournaments'); });
    });
    view.querySelector('#leave')?.addEventListener('click', async (e) => {
      if (!(await confirmSheet({ title: 'Leave tournament?', message: t.entryFee ? 'Your entry fee will be refunded to your wallet.' : 'You can join again while spots are open.', confirm: 'Leave', danger: true }))) return;
      busy(e.currentTarget, async () => { await post(`/tournaments/${t.id}/leave`); toast('You left the tournament'); refreshProfile(); load(); });
    });
    if (ffa) bindFFA(view, t, standings, load);
    view.querySelector('#pick-mvp')?.addEventListener('click', () => pickMVP(t, load));
    view.querySelectorAll('[data-manage]').forEach((b) => (b.onclick = () => manageTeam(t, t.teams.teams.find((x) => x.captainId === b.dataset.manage), load)));
    bindTipButtons(view);
    bindSponsor(view, t.id, load);
    drawTab();

    function drawTab() {
      view.querySelectorAll('[data-tab]').forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
      const el = view.querySelector('#tab-body');
      if (tab === 'chat' && !chatOK) tab = 'overview';
      if (tab === 'chat') { mountCupChat(el, t); return; }
      if (tab === 'overview') el.innerHTML = String(overview(t));
      else if (tab === 'table') el.innerHTML = String(ffa ? ffaTable(t, standings, uid) : table(t, standings, uid));
      else if (tab === 'bracket') el.innerHTML = String(bracket(t, matches, uid));
      else el.innerHTML = String(matches.length ? html`<div class="list">${matches.map(matchRow)}</div>`
        : html`<div class="card flat">${empty('list', 'No matches yet', 'Fixtures are created automatically when the tournament is full.')}</div>`);
      onlineDots(el);
    }
  }

  async function join(t, btn) {
    const profile = store.get().profile;
    if (needsConsent(profile)) return consentGate(profile, () => refreshProfile());
    if (!hasGameProfile(t.game)) return gameIdSheet(t.game, () => join(t, btn));
    if (t.entryFee && profile.balance < t.entryFee) {
      toast('Top up your wallet to pay the entry fee.', 'info');
      return navigate('/wallet?deposit=' + Math.ceil((t.entryFee - profile.balance) / 100));
    }
    if (t.teamSize) return teamJoinSheet(t, () => { refreshProfile(); refreshCurrent(); load(); });
    if (t.entryFee && !(await confirmSheet({ title: `Join ${t.name}?`, message: `${money(t.entryFee, t.currency)} will be taken from your wallet. Refundable until the tournament starts.`, confirm: 'Pay & join' }))) return;
    busy(btn, async () => {
      let started, waitlisted;
      try {
        ({ started, waitlisted } = await post(`/tournaments/${t.id}/join`));
      } catch (e) {
        // Out of entries, or members-only early sign-up: offer the plans.
        if (e.status === 403 && /entries|Members/.test(e.message)) {
          if (await confirmSheet({ title: 'Membership needed', message: e.message, confirm: 'See plans' })) navigate('/membership');
          return;
        }
        throw e;
      }
      if (waitlisted) { toast("You're on the waitlist. We'll tell you if a spot opens."); return load(); }
      toast(started ? 'The tournament is full and has started. Check your first match!' : "You're in! We'll notify you when it starts.");
      refreshProfile(); refreshCurrent(); load();
    });
  }

  await load();
}

// ── Team cups ─────────────────────────────────────────────────────────
const myMix = (t) => !!t.teams?.teams.find((x) => x.captainId === t.teams.myTeam)?.mix;

function teamStatus(t) {
  const st = t.teams;
  if (st.mySolo) {
    const need = st.teamSize - (st.solo.length % st.teamSize || st.teamSize);
    return `You're in the solo pool: ${need ? `${need} more player${need === 1 ? '' : 's'} needed for a team` : 'a team forms with the next players'}`;
  }
  const team = st.teams.find((x) => x.captainId === st.myTeam);
  return team ? `You're in ${team.name}${st.captain ? ' (captain)' : ''}` : "You're registered";
}

function teamsSection(t, uid) {
  const st = t.teams;
  const mvpPrize = st.mvpPrizes ? tournamentPrizes({ ...t, fixedPrizes: st.mvpPrizes }).list[0] : 0;
  const canPick = can('cups') && t.status === 'finished' && !st.mvp && mvpPrize > 0;
  const winner = st.teams.find((x) => x.captainId === t.winnerId);
  return html`<section class="section"><div class="section-head"><h2 class="h2">${ic('users')} Teams</h2>
      <span class="small muted">${t.teamSize}v${t.teamSize}${mvpPrize ? html` · MVP ${money(mvpPrize, tournamentPrizes(t).cur)}` : ''}</span></div>
    ${st.mvp ? html`<div class="notice brand" style="margin-bottom:12px">${ic('star')}<div><b>MVP: ${st.mvp.username}</b><div class="small">Best player of the winning team.</div></div></div>` : ''}
    ${canPick ? html`<button class="btn primary block" id="pick-mvp" style="margin-bottom:12px">${ic('star')} Pick the MVP of ${winner?.name || 'the winning team'}</button>` : ''}
    ${st.teams.length ? html`<div class="stack">${st.teams.map((tm) => html`<div class="card team-card ${tm.captainId === st.myTeam ? 'mine' : ''}">
      <div class="row between" style="gap:8px"><div class="h3">${tm.name}${tm.captainId === t.winnerId ? html` <span class="badge brand">${ic('trophy')} Winners</span>` : ''}</div>
        ${tm.mix ? html`<span class="badge">Mix team</span>` : ''}</div>
      <div class="member-strip">${tm.players.map((p, i) => html`<a class="member" href="/players/${p.userId}"><span class="av-dot" data-online-uid="${p.userId}">${avatar(p.username, p.avatarUrl, 'sm')}</span>
        <span class="tiny ellipsis">${p.userId === uid ? 'You' : p.username}</span>${i === 0 ? html`<span class="tiny brand-text">Captain</span>` : st.mvp?.userId === p.userId ? html`<span class="tiny brand-text">MVP</span>` : ''}</a>`)}</div>
      ${canManage(t, tm, uid) ? html`<button class="btn ghost sm" data-manage="${tm.captainId}" style="margin-top:10px">${ic('users')} ${can('cups') ? 'Manage team' : 'Swap a player'}</button>` : ''}
    </div>`)}</div>` : html`<div class="card flat">${empty('users', 'No teams yet', `Enter your team of ${t.teamSize}, or join solo and we'll put you in a team.`)}</div>`}
    ${t.status === 'open' && st.solo.length ? html`<p class="small muted" style="margin-top:10px">${ic('user')} ${st.solo.length} solo player${st.solo.length === 1 ? '' : 's'} waiting · a Mix team forms at ${t.teamSize}.</p>` : ''}
  </section>`;
}

async function teamJoinSheet(t, done) {
  const uid = store.get().profile?.id;
  let teams = [];
  try { ({ teams } = await get('/teams/mine')); } catch { /* solo is still possible */ }
  const mine = teams.filter((x) => x.game === t.game && x.captainId === uid);
  sheet(String(html`${sheetHead(`Join ${t.name}`, `${t.teamSize}v${t.teamSize}. Every player uses 1 entry.`)}
    <div class="list">
      ${mine.map((tm) => { const active = tm.members.filter((m) => m.status === 'active'); return html`<button class="list-row" type="button" data-team="${tm.id}" ${active.length < t.teamSize ? 'disabled' : ''}>
        <div class="icon-tile brand">${ic('users')}</div><div class="grow"><div class="h3">Enter ${tm.name}</div>
        <div class="small muted">${active.length < t.teamSize ? `Needs ${t.teamSize} active players (has ${active.length})` : `${active.length} players · you pick ${t.teamSize}`}</div></div>${ic('chevronRight', 'chev')}</button>`; })}
      <button class="list-row" type="button" data-solo><div class="icon-tile">${ic('user')}</div><div class="grow"><div class="h3">Join solo</div>
        <div class="small muted">No team? We group solo players into Mix teams of ${t.teamSize}.</div></div>${ic('chevronRight', 'chev')}</button>
    </div>
    ${mine.length ? '' : html`<p class="small muted" style="margin-top:12px">Captain of a team? <a href="/teams">Create your ${t.gameName} team</a> and invite your squad, then come back to enter it.</p>`}`), {
    label: 'Join team cup',
    onMount(root, close) {
      root.querySelector('[data-solo]').onclick = (e) => busy(e.currentTarget, async () => {
        const { started } = await post(`/tournaments/${t.id}/join`, {});
        close(); toast(started ? 'The cup is full and has started!' : "You're in the solo pool. We'll tell you when your team is ready."); done();
      });
      root.querySelectorAll('[data-team]').forEach((b) => (b.onclick = () => { close(); pickLineup(t, mine.find((x) => x.id === b.dataset.team), done); }));
    },
  });
}

function pickLineup(t, team, done) {
  const uid = store.get().profile?.id;
  const others = team.members.filter((m) => m.status === 'active' && m.userId !== uid);
  sheet(String(html`${sheetHead(`${team.name} line-up`, `Pick ${t.teamSize - 1} players to play with you.`)}
    <form id="lineup"><div class="list">${others.map((m, i) => html`<label class="list-row"><input type="checkbox" name="p" value="${m.userId}" ${i < t.teamSize - 1 ? 'checked' : ''}>
      ${avatar(m.username, m.avatarUrl, 'sm')}<div class="grow"><div class="h3">${m.username}</div><div class="small muted">${m.gamertag || 'No game name yet'}</div></div></label>`)}</div>
      <p class="small muted" id="lu-count" style="margin-top:10px"></p>
      <div class="sheet-actions"><button class="btn primary block" type="submit">${ic('trophy')} Enter team</button></div></form>`), {
    label: 'Pick line-up',
    onMount(root, close) {
      const f = root.querySelector('#lineup');
      const count = () => { const n = f.querySelectorAll('[name=p]:checked').length; root.querySelector('#lu-count').textContent = `${n + 1} of ${t.teamSize} picked (including you)`; return n; };
      f.onchange = count; count();
      f.onsubmit = (e) => {
        e.preventDefault();
        if (count() !== t.teamSize - 1) return toast(`Pick exactly ${t.teamSize - 1} players`, 'err');
        busy(f.querySelector('[type=submit]'), async () => {
          const players = [...f.querySelectorAll('[name=p]:checked')].map((x) => x.value);
          const { started } = await post(`/tournaments/${t.id}/join`, { teamId: team.id, players });
          close(); toast(started ? 'Your team is in and the cup has started!' : `${team.name} is in! Your players were told.`); done();
        });
      };
    },
  });
}

// Admins change any team while the cup is open or running; a captain swaps
// players of their saved team before it starts.
const canManage = (t, tm, uid) => (can('cups') && ['open', 'active'].includes(t.status))
  || (t.status === 'open' && !tm.mix && tm.captainId === uid && tm.players.length > 1);

function manageTeam(t, tm, reload) {
  if (!tm) return;
  const admin = can('cups');
  sheet(String(html`${sheetHead(tm.name, admin ? (t.status === 'open' ? 'Swap a player or change the captain. The team keeps its spot.' : "Swap a player or change the captain. The team keeps its place and its results; the change counts from their next match.") : 'Swap a teammate for another member of your team. Your spot is kept.')}
    <div class="list">${tm.players.map((p, i) => html`<div class="list-row" style="flex-wrap:wrap">${avatar(p.username, p.avatarUrl, 'sm')}
      <div class="grow" style="min-width:0"><div class="h3 ellipsis">${p.username}${i === 0 ? html` <span class="tiny brand-text">Captain</span>` : ''}</div><div class="tiny faint ellipsis">${p.gamertag}</div></div>
      ${i === 0 ? '' : html`<div class="row" style="gap:8px;flex:none">
        ${admin ? html`<button class="btn ghost sm" data-cap="${p.userId}" data-name="${p.username}">Make captain</button>` : ''}
        <button class="btn secondary sm" data-out="${p.userId}" data-name="${p.username}">Swap</button></div>`}</div>`)}</div>
    ${admin ? html`<p class="tiny faint" style="margin-top:12px">To swap the captain, make someone else captain first. Settle any result that's waiting before changing a team.</p>` : ''}`), {
    label: 'Manage team',
    onMount(root, close) {
      const done = (msg) => { close(); toast(msg); reload(); };
      root.querySelectorAll('[data-cap]').forEach((b) => (b.onclick = () => reasonSheet(`Make ${b.dataset.name} captain?`, `They post the game room and upload results for ${tm.name}. Everyone in the team is told.`, 'Make captain',
        (reason) => post(`/admin/tournaments/${t.id}/team/captain`, { userId: b.dataset.cap, reason }).then(({ username }) => done(`${username} is captain`)))));
      root.querySelectorAll('[data-out]').forEach((b) => (b.onclick = () => (admin ? adminSwap : captainSwap)(t, tm, b.dataset.out, b.dataset.name, done)));
    },
  });
}

function reasonSheet(title, sub, label, send) {
  sheet(String(html`${sheetHead(title, sub)}
    <form id="why"><label class="field"><span class="label">Reason <span class="faint">(the team sees it)</span></span><input class="input" name="reason" maxlength="200" required placeholder="e.g. Captain hasn't been online for 2 days"></label>
      <div class="sheet-actions"><button class="btn primary block">${label}</button></div></form>`), {
    label,
    onMount(r, close) {
      r.querySelector('#why').onsubmit = (e) => { e.preventDefault(); busy(e.target.querySelector('button'), async () => { await send(new FormData(e.target).get('reason')); close(); }); };
    },
  });
}

function adminSwap(t, tm, oldID, oldName, done) {
  sheet(String(html`${sheetHead(`Swap ${oldName}`, `The new player takes their place in ${tm.name}${t.status === 'active' ? ' from the next match' : ''}.`)}
    <form id="swap"><label class="field"><span class="label">New player (username)</span><input class="input" name="with" required autocomplete="off" placeholder="e.g. Kofi"></label>
      <label class="field"><span class="label">Reason <span class="faint">(the players see it)</span></span><input class="input" name="reason" maxlength="200" required placeholder="e.g. Didn't reply for 2 days"></label>
      <div class="sheet-actions"><button class="btn primary block">Swap player</button></div></form>`), {
    label: 'Swap player',
    onMount(r, close) {
      r.querySelector('#swap').onsubmit = (e) => { e.preventDefault(); const d = new FormData(e.target);
        busy(e.target.querySelector('button'), async () => { const { username } = await post(`/admin/tournaments/${t.id}/team/swap`, { userId: oldID, with: d.get('with'), reason: d.get('reason') }); close(); done(`${username} is in ${tm.name}`); }); };
    },
  });
}

// The captain picks the replacement from their saved team's other members.
async function captainSwap(t, tm, oldID, oldName, done) {
  const uid = store.get().profile?.id;
  let teams = [];
  try { ({ teams } = await get('/teams/mine')); } catch (e) { return toast(e.message, 'err'); }
  const playing = new Set(tm.players.map((p) => p.userId));
  const team = teams.find((x) => x.game === t.game && x.captainId === uid && x.name === tm.name)
    || teams.find((x) => x.game === t.game && x.captainId === uid);
  const bench = (team?.members || []).filter((m) => m.status === 'active' && !playing.has(m.userId));
  sheet(String(html`${sheetHead(`Swap ${oldName}`, 'Pick who plays instead. They get a notification.')}
    ${bench.length ? html`<div class="list">${bench.map((m) => html`<button class="list-row" type="button" data-in="${m.userId}">${avatar(m.username, m.avatarUrl, 'sm')}
      <div class="grow"><div class="h3">${m.username}</div></div>${ic('chevronRight', 'chev')}</button>`)}</div>`
      : html`<div class="card flat">${empty('users', 'Nobody else in your team', 'Invite a player to your team on the Teams page. Once they accept, come back and swap them in.')}</div>
        <div class="sheet-actions"><a class="btn primary block" href="/teams">${ic('users')} Go to Teams</a></div>`}`), {
    label: 'Swap player',
    onMount(r, close) {
      r.querySelectorAll('[data-in]').forEach((b) => (b.onclick = () => busy(b, async () => {
        const { username } = await post(`/tournaments/${t.id}/team/swap`, { userId: oldID, with: b.dataset.in });
        close(); done(`${username} is in, ${oldName} is out`);
      })));
    },
  });
}

function pickMVP(t, reload) {
  const winner = t.teams.teams.find((x) => x.captainId === t.winnerId);
  if (!winner) return;
  sheet(String(html`${sheetHead('Pick the MVP', `Check the final scoreboard (Matches tab → the final). The MVP gets the MVP prize instead of their share.`)}
    <div class="list">${winner.players.map((p) => html`<button class="list-row" type="button" data-mvp="${p.userId}">${avatar(p.username, p.avatarUrl, 'sm')}
      <div class="grow"><div class="h3">${p.username}</div><div class="small muted">${p.gamertag}</div></div>${ic('star')}</button>`)}</div>`), {
    label: 'Pick MVP',
    onMount(root, close) {
      root.querySelectorAll('[data-mvp]').forEach((b) => (b.onclick = async () => {
        const p = winner.players.find((x) => x.userId === b.dataset.mvp);
        if (!(await confirmSheet({ title: `${p.username} is the MVP?`, message: 'They get the MVP bonus now. This can\'t be changed.', confirm: 'Confirm MVP' }))) return;
        busy(b, async () => { await api('POST', `/admin/tournaments/${t.id}/mvp`, { userId: p.userId }); close(); toast(`${p.username} is the MVP`); reload(); });
      }));
    },
  });
}

// Check-in box: shown to players (and waitlist) of a cup that asks for it.
function checkinBox(t) {
  if (!t.checkin || !t.startsAt || t.status !== 'open' || !(t.joined || t.waitlistPos)) return '';
  const opens = new Date(new Date(t.startsAt).getTime() - 30 * 60000);
  if (t.checkedIn) return html`<div class="notice brand" style="margin-top:12px">${ic('checkCircle')}<div class="small"><b>You're checked in.</b> Be ready in the game at the start.</div></div>`;
  if (t.teamSize && t.teams && !t.teams.captain) return html`<div class="notice" style="margin-top:12px">${ic('info')}<div class="small">Your captain checks in for the team in the 30 minutes before the start.</div></div>`;
  if (new Date() < opens) return html`<div class="notice" style="margin-top:12px">${ic('clock')}<div class="small"><b>Check-in opens ${opens.toLocaleString(undefined, { weekday: 'short', hour: 'numeric', minute: '2-digit' })}</b> (30 minutes before). ${t.waitlistPos ? "Check in then to be ready for a free spot." : "If you don't check in, your spot goes to the waitlist."}</div></div>`;
  return html`<button class="btn primary block" id="checkin" style="margin-top:12px">${ic('checkCircle')} I'm here: check in</button>
    <p class="tiny faint center" style="margin-top:6px">Check in before the start or you lose your spot.</p>`;
}

const lastSeenText = (p) => (p.online ? 'Online now' : p.lastSeen ? `Last seen ${timeAgo(p.lastSeen)}` : 'Not seen yet');

// Players, check-in and waitlist with when each was last online. Admins can
// replace or remove a player here; the host can see it.
export async function rosterSheet(t, reload) {
  const { players, waitlist } = await get(`/tournaments/${t.id}/roster`);
  const admin = can('cups');
  const live = ['open', 'active'].includes(t.status);
  const row = (p, inCup) => html`<div class="list-row" style="flex-wrap:wrap">
    <span class="av-dot ${p.online ? 'on' : ''}">${avatar(p.username, null, 'sm')}</span>
    <div class="grow" style="min-width:0"><div class="h3 ellipsis">${p.teamName ? html`${p.teamName} <span class="faint small">· ${p.username}</span>` : p.username}</div>
      <div class="tiny ${p.online ? 'brand-text' : 'faint'} ellipsis">${lastSeenText(p)}${p.gamertag ? ` · ${p.gamertag}` : ''}</div></div>
    ${t.checkin && t.status === 'open' ? html`<span class="badge ${p.checkedIn ? 'brand' : ''}" style="flex:none">${p.checkedIn ? 'Checked in' : 'Not in yet'}</span>` : ''}
    ${admin && inCup && live ? html`<div class="row" style="width:100%;justify-content:flex-end;gap:8px;margin-top:8px">
      ${t.teamSize ? '' : html`<button class="btn ghost sm" data-swap="${p.userId}" data-name="${p.username}">Replace</button>`}
      <button class="btn danger sm" data-rm="${p.userId}" data-name="${p.username}">${t.status === 'open' ? 'Remove' : 'Disqualify'}</button></div>` : ''}</div>`;
  sheet(String(html`${sheetHead('Players', `${players.length}/${t.maxPlayers} ${t.teamSize ? 'teams' : 'players'}${waitlist.length ? ` · ${waitlist.length} waiting` : ''}`)}
    <div class="list">${players.length ? players.map((p) => row(p, true)) : html`<div class="list-row muted small">Nobody yet</div>`}</div>
    ${waitlist.length ? html`<div class="h3" style="margin-top:16px">Waitlist</div><p class="tiny faint">First in line gets the next free spot.</p>
      <div class="list" style="margin-top:8px">${waitlist.map((p) => row(p, false))}</div>` : ''}
    <p class="tiny faint" style="margin-top:12px">"Last seen" is when they last had CrestArena open. Players who haven't been on for days may not show up.</p>`), {
    label: 'Players',
    onMount(root, close) {
      const done = (msg) => { close(); toast(msg); reload(); };
      root.querySelectorAll('[data-swap]').forEach((b) => (b.onclick = () => sheet(String(html`${sheetHead(`Replace ${b.dataset.name}`, t.status === 'open' ? 'The new player takes their spot' : "The new player takes over their unplayed matches. Results already played stay.")}
        <form id="swap"><label class="field"><span class="label">New player (username)</span><input class="input" name="with" required autocomplete="off" placeholder="e.g. Kofi"></label>
          <label class="field"><span class="label">Reason <span class="faint">(both players see it)</span></span><input class="input" name="reason" maxlength="200" required placeholder="e.g. Didn't reply for 2 days"></label>
          <div class="sheet-actions"><button class="btn primary block">Replace</button></div></form>`), {
        label: 'Replace player',
        onMount(r2, close2) {
          r2.querySelector('#swap').onsubmit = (e) => { e.preventDefault(); const d = new FormData(e.target);
            busy(e.target.querySelector('button'), async () => { const { username } = await post(`/admin/tournaments/${t.id}/replace`, { userId: b.dataset.swap, with: d.get('with'), reason: d.get('reason') }); close2(); done(`${username} is in`); }); };
        },
      })));
      root.querySelectorAll('[data-rm]').forEach((b) => (b.onclick = () => sheet(String(html`${sheetHead(`${t.status === 'open' ? 'Remove' : 'Disqualify'} ${b.dataset.name}?`, t.status === 'open' ? 'They leave the cup (any entry fee is refunded). The next on the waitlist gets the spot.' : 'Their unfinished matches go to their opponents')}
        <form id="rm"><label class="field"><span class="label">Reason <span class="faint">(the player sees it)</span></span><input class="input" name="reason" maxlength="200" required></label>
          <div class="sheet-actions"><button class="btn danger block">Confirm</button></div></form>`), {
        label: 'Remove player',
        onMount(r2, close2) {
          r2.querySelector('#rm').onsubmit = (e) => { e.preventDefault();
            busy(e.target.querySelector('button'), async () => { await post(`/admin/tournaments/${t.id}/remove`, { userId: b.dataset.rm, reason: new FormData(e.target).get('reason') }); close2(); done('Done'); }); };
        },
      })));
    },
  });
}

// Edit a cup after posting. Prizes, entry, game and format can't change; round
// length, size and members-only only until the cup starts.
// ISO time → the value a datetime-local input wants, in the viewer's time zone.
const localInput = (iso) => { const d = new Date(iso); d.setMinutes(d.getMinutes() - d.getTimezoneOffset()); return d.toISOString().slice(0, 16); };
const SIZES = { knockout: [4, 8, 16, 32, 64], swiss: [8, 16, 32], league: [4, 5, 6, 7, 8] };
function editCup(t, reload) {
  const open = t.status === 'open';
  const hostCup = !!t.hostId;
  const sizes = hostCup && !t.entryFee ? (SIZES[t.format] || []).filter((n) => n > t.playerCount || n === t.maxPlayers) : [];
  sheet(String(html`${sheetHead('Edit cup', 'Prizes stay the same. Players who joined get a notification.')}
    <div class="field"><span class="label">Cover picture <span class="faint">(optional, wide pictures look best)</span></span>
      <div class="cup-cover cover-edit" id="cover-preview">${t.coverUrl ? html`<img src="${t.coverUrl}" alt="Cover">` : html`<span class="small">${ic('image')} No picture yet</span>`}</div>
      <input type="file" id="cover-file" accept="image/jpeg,image/png,image/webp" class="sr-only">
      <div class="row" style="gap:8px;margin-top:8px"><button type="button" class="btn secondary sm" id="cover-pick">${ic('image')} ${t.coverUrl ? 'Change picture' : 'Add picture'}</button>
        <button type="button" class="btn ghost sm" id="cover-remove" ${t.coverUrl ? '' : 'hidden'}>${ic('trash')} Remove</button></div>
      <span class="hint">Your cup logo, a game poster or a sponsor banner. No offensive pictures: they'll be removed.</span></div>
    <form id="edit-form">
      <label class="field"><span class="label">Name</span>
        <input class="input" name="name" required minlength="3" maxlength="40" value="${t.name}"></label>
      <label class="field"><span class="label">Description and rules <span class="faint">(optional)</span></span>
        <textarea class="input" name="description" rows="4" maxlength="600" placeholder="E.g. No legendary players. 6-minute halves. Join our WhatsApp group for updates.">${t.description || ''}</textarea></label>
      ${open ? html`
        <label class="field"><span class="label">Time per round</span>
          ${hostCup ? html`<select class="input" name="roundHours">${[12, 24, 48].map((h) => html`<option value="${h}" ${h === t.roundHours ? 'selected' : ''}>${h} hours</option>`)}</select>`
            : html`<input class="input num" name="roundHours" type="number" min="1" max="168" value="${t.roundHours}">`}</label>
        ${sizes.length > 1 ? html`<label class="field"><span class="label">Players</span>
          <select class="input" name="maxPlayers">${sizes.map((n) => html`<option value="${n}" ${n === t.maxPlayers ? 'selected' : ''}>${n} players</option>`)}</select>
          ${t.playerCount ? html`<span class="hint">${t.playerCount} joined already</span>` : ''}</label>` : ''}
        ${t.format !== 'ffa' ? html`<label class="field"><span class="label">Start time <span class="faint">(optional, your local time)</span></span>
          <input class="input" type="datetime-local" name="startsAt" value="${t.startsAt ? localInput(t.startsAt) : ''}">
          <span class="hint">The cup starts by itself at this time. Players get a countdown each day and a reminder 15 minutes before. Clear it to remove the time.</span></label>
        <label class="check" style="margin-top:12px"><input type="checkbox" name="checkin" ${t.checkin ? 'checked' : ''}><span>Players must check in (30 minutes before the start). No-shows lose their spot to the waitlist.</span></label>` : ''}
        ${hostCup ? html`<label class="check" style="margin-top:14px"><input type="checkbox" name="membersOnly" ${t.membersOnly ? 'checked' : ''}><span>Members only (players with a paid plan)</span></label>` : ''}`
      : html`<p class="small muted" style="margin-top:12px">The cup has started, so only the name and description can change.</p>`}
      <div class="notice" style="margin-top:14px">${ic('lock')}<div class="small">The prize${t.entryFee ? ', entry fee' : ''}, game and format can't be changed after posting. To change those, cancel and post a new cup.</div></div>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Save changes</button></div>
    </form>`), {
    label: 'Edit cup',
    onMount(root, close) {
      bindCover(root, t, reload);
      const f = root.querySelector('#edit-form');
      f.onsubmit = (e) => {
        e.preventDefault();
        const d = new FormData(f);
        busy(f.querySelector('[type=submit]'), async () => {
          const { changed } = await post(`/tournaments/${t.id}/edit`, {
            name: d.get('name'), description: d.get('description') || '',
            roundHours: Number(d.get('roundHours') || t.roundHours),
            maxPlayers: Number(d.get('maxPlayers') || t.maxPlayers),
            membersOnly: open && hostCup ? d.get('membersOnly') === 'on' : t.membersOnly,
            startsAt: open && t.format !== 'ffa' ? (d.get('startsAt') ? new Date(d.get('startsAt')).toISOString() : '') : undefined,
            checkin: open && t.format !== 'ffa' ? d.get('checkin') === 'on' : undefined,
          });
          close();
          toast(changed ? 'Cup updated' : 'Nothing changed');
          if (changed) reload();
        });
      };
    },
  });
}

// Shrinks a picture in the browser before upload (the server crops it to 16:9).
async function coverJpeg(file, maxSide = 1600) {
  const bitmap = await createImageBitmap(file).catch(() => null);
  if (!bitmap) throw new Error("We couldn't open that picture. Try a JPG or PNG.");
  const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height));
  const canvas = Object.assign(document.createElement('canvas'), { width: Math.round(bitmap.width * scale), height: Math.round(bitmap.height * scale) });
  canvas.getContext('2d').drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close?.();
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.9));
}

// The cover picture saves as soon as it's chosen.
function bindCover(root, t, reload) {
  const input = root.querySelector('#cover-file');
  const pick = root.querySelector('#cover-pick');
  const remove = root.querySelector('#cover-remove');
  const preview = root.querySelector('#cover-preview');
  pick.onclick = () => input.click();
  input.onchange = () => {
    const file = input.files[0];
    input.value = '';
    if (!file) return;
    if (file.size > 25 * 1024 * 1024) return toast('That picture is too large', 'err');
    busy(pick, async () => {
      const blob = await coverJpeg(file);
      const fd = new FormData();
      fd.append('image', blob, 'cover.jpg');
      const { coverUrl } = await api('PUT', `/tournaments/${t.id}/cover`, fd, { form: true });
      t.coverUrl = coverUrl;
      preview.innerHTML = String(html`<img src="${coverUrl}" alt="Cover">`);
      remove.hidden = false;
      toast('Cover picture saved');
      reload();
    });
  };
  remove.onclick = () => busy(remove, async () => {
    await api('DELETE', `/tournaments/${t.id}/cover`);
    t.coverUrl = '';
    preview.innerHTML = String(html`<span class="small">${ic('image')} No picture yet</span>`);
    remove.hidden = true;
    toast('Cover picture removed');
    reload();
  });
}

function overview(t) {
  const prizes = tournamentPrizes(t);
  const fixed = !!t.fixedPrizes;
  const places = prizes.list.map((p, i) => [i + 1, p, t.prizeSplit?.[i]]).filter(([, p]) => p > 0);
  const other = fixed && Object.keys(t.fixedPrizes).find((c) => c !== prizes.cur);
  const rules = {
    league: html`<li class="ok">${ic('check')}<span>Everyone plays everyone once. Win = 3 pts, draw = 1.</span></li>
                 <li class="ok">${ic('check')}<span>Ties are split by goal difference, then goals scored.</span></li>`,
    swiss: html`<li class="ok">${ic('check')}<span>${t.totalRounds} rounds. Each round you play one match against a player on similar points, never the same opponent twice.</span></li>
                <li class="ok">${ic('check')}<span>Win = 3 pts, draw = 1. Nobody is knocked out; the top of the table wins.</span></li>
                <li class="ok">${ic('check')}<span>Ties are split by goal difference, then goals scored.</span></li>`,
    ffa: html`<li class="ok">${ic('check')}<span>Everyone plays at the same time in <b>one game room</b> (up to ${t.maxPlayers} players).</span></li>
              <li class="ok">${ic('check')}<span>${t.hostId ? 'The host' : 'A player'} creates the private room and posts the <b>Room ID and password</b> here. You get a loud alert: join straight away.${t.hostId ? '' : ' From 30 minutes before the start, any player can volunteer to host; otherwise one is picked at start time.'}</span></li>
              <li class="ok">${ic('check')}<span>${t.settings?.scoreLimit ? `First to ${t.settings.scoreLimit} wins. If time runs out, the highest score wins.` : 'The highest score wins.'} A tie for 1st is settled by a 1v1 tiebreak.</span></li>
              <li class="ok">${ic('check')}<span>After the game, players report the result with the final scoreboard. Two matching reports pay the winner; if reports disagree, an admin checks the screenshots.</span></li>`,
    knockout: gameInfo(t.game).football === false
      ? html`<li class="ok">${ic('check')}<span>Lose once and you're out. Every match needs a winner: play a deciding round if it's level.</span></li>`
      : html`<li class="ok">${ic('check')}<span>Lose once and you're out. Draws go to penalties.</span></li>
                   <li class="ok">${ic('check')}<span>Upload the screen that shows the penalty shoot-out if there is one.</span></li>`,
  };
  return html`
    <div class="card"><div class="h3">Prizes</div>
      ${places.length ? html`<div class="list" style="margin-top:12px">${places.map(([pos, p, pct]) => html`
        <div class="list-row"><div class="icon-tile ${pos === 1 ? 'brand' : ''}">${ic(pos === 1 ? 'crown' : 'trophy')}</div>
        <div class="grow">${ordinal(pos)} place${t.teamSize ? html`<div class="tiny faint">each player of the team</div>` : ''}</div><div style="text-align:right"><b class="num">${money(p, prizes.cur)}</b>
        ${other ? html`<div class="tiny faint">${money(t.fixedPrizes[other][pos - 1], other)}</div>` : pct ? html`<div class="tiny faint">${pct}% of pool</div>` : ''}</div></div>`)}</div>`
      : html`<p class="muted small" style="margin-top:8px">No cash prizes for this tournament.</p>`}
      ${t.teams?.mvpPrizes ? (() => { const m = tournamentPrizes({ ...t, fixedPrizes: t.teams.mvpPrizes }); return html`<div class="list-row" style="margin-top:8px"><div class="icon-tile brand">${ic('star')}</div>
        <div class="grow">MVP<div class="tiny faint">best player of the winning team, instead of their share</div></div><b class="num">${money(m.list[0], m.cur)}</b></div>`; })() : ''}
      <p class="tiny faint" style="margin-top:10px">${t.hostId
        ? `Prize pool put up by the host (${t.hostName}) and held by CrestArena until the cup ends. Winners in the other currency get the same value at the market rate.`
        : fixed
        ? 'Fixed prizes, the same for every player. Winners are paid in their own currency.'
        : `Prize amounts shown for a full tournament${t.entryFee ? ', as a share of total entry fees' : ''}.`}</p>
    </div>
    <div class="card" style="margin-top:12px"><div class="h3">How it works</div>
      <ul class="checklist" style="margin-top:12px">
        ${rules[t.format] || rules.knockout}
        ${t.teamSize ? html`<li class="ok">${ic('check')}<span>Teams of ${t.teamSize}. Captains enter a saved team; solo players are grouped into Mix teams. Each team's captain posts the room and uploads the result; every player can see the match.</span></li>
        <li class="ok">${ic('check')}<span>Prizes are paid to every player of the team. After the final, an admin picks the MVP from the scoreboard.</span></li>` : ''}
        ${t.format === 'ffa' ? '' : html`<li class="ok">${ic('check')}<span>Each round has ${t.roundHours} hours. Play your match and upload the ${resultScreen(t.game)}.</span></li>
        <li class="ok">${ic('check')}<span>Your opponent has 15 minutes to dispute. Disputes are decided by an admin.</span></li>`}
        <li class="ok">${ic('check')}<span>Prizes are paid to your wallet automatically when the tournament ends.</span></li>
      </ul></div>`;
}

function table(t, rows, uid) {
  if (!rows?.length) return html`<div class="card flat">${empty('list', 'No players yet', 'The table appears once players join.')}</div>`;
  const paid = tournamentPrizes(t).list.filter((p) => p > 0).length;
  return html`<div class="card" style="padding:6px 4px;overflow-x:auto"><table class="table">
    <thead><tr><th>#</th><th>Player</th><th>P</th><th>W</th><th>D</th><th>L</th><th>GD</th><th>Pts</th></tr></thead>
    <tbody>${rows.map((r, i) => html`<tr class="${r.userId === uid ? 'me' : ''} ${i < paid ? 'prize' : ''}">
      <td class="pos">${i + 1}</td><td><div class="row" style="gap:8px" data-player="${r.userId === uid ? '' : r.userId}">${dotAvatar(r.userId, r.username, r.avatarUrl, "sm")}<div style="min-width:0"><div class="row" style="gap:6px"><span class="ellipsis" style="max-width:120px">${r.userId === uid ? "You" : r.username}</span>${tierBadge(r.tier)}</div><div class="tiny faint">${r.gamertag}</div></div></div></td>
      <td>${r.played}</td><td>${r.wins}</td><td>${r.draws}</td><td>${r.losses}</td><td>${r.goalsFor - r.goalsAgainst}</td><td class="pts">${r.points}</td></tr>`)}</tbody>
  </table></div><p class="tiny faint" style="margin-top:8px">Green positions win prizes.</p>`;
}

function bracket(t, matches, uid) {
  if (!matches.length) return html`<div class="card flat">${empty('trophy', 'Bracket not drawn yet', 'Players are paired randomly when the tournament fills up.')}</div>`;
  const rounds = [...new Set(matches.map((m) => m.round))].sort((a, b) => a - b);
  const name = (id, n) => (id === uid ? 'You' : id ? n : 'Bye');
  const roundTitle = (r) => {
    const n = matches.filter((m) => m.round === r && !m.thirdPlace).length;
    return n === 1 ? 'Final' : n === 2 ? 'Semi-finals' : n <= 4 ? 'Quarter-finals' : 'Round ' + r;
  };
  // The 3rd-place match sits under the final, with its own label.
  return html`<div class="bracket">${rounds.map((r) => html`<div class="round"><div class="round-title">${roundTitle(r)}</div>
    ${matches.filter((m) => m.round === r).sort((a, b) => a.thirdPlace - b.thirdPlace).map((m) => html`${m.thirdPlace ? html`<div class="round-title" style="margin-top:12px">3rd place</div>` : ''}<a class="tie" href="/match/${m.id}" style="color:inherit">
      <div class="${m.winnerId && m.winnerId === m.homeId ? 'won' : ''}"><span class="ellipsis">${name(m.homeId, m.homeName)}</span><b class="num">${m.scoreHome ?? ''}</b></div>
      <div class="${m.winnerId && m.winnerId === m.awayId ? 'won' : ''}"><span class="ellipsis">${name(m.awayId, m.awayName)}</span><b class="num">${m.scoreAway ?? ''}</b></div>
    </a>`)}</div>`)}</div>`;
}

// ── Free-for-All cups: one game room for everyone ─────────────────────
const JOIN_STEPS = ['Open the game → Multiplayer → the ≡ menu (top right) → Private.', 'Tap the home icon, search the Room ID and enter the password.', 'Wait in the room. The host starts when everyone is in.'];
const HOST_STEPS = ['Open the game → Multiplayer → the ≡ menu (top right) → Private.', 'Set the mode, score limit, time limit and map exactly as in Room settings, and set a password.', 'Post the Room ID and password below: every player gets a loud alert. Don’t leave the room (the ID changes).'];

// Who runs the room before it is posted: a volunteer, a picked player, or the cup's host.
function roomHostCard(t, f, uid) {
  const live = ['open', 'active'].includes(t.status);
  if (!live || t.room || !t.joined || t.canManage) return '';
  if (f.roomHostId === uid) return ''; // shown as "You run this room"
  if (f.roomHostId) return html`<div class="notice brand" style="margin-top:12px">${ic('crown')}<div class="small"><b><span data-player="${f.roomHostId}" style="text-decoration:underline">${f.roomHostName}</span> is hosting the room.</b>
    You'll get a loud alert with the Room ID.${f.roomHostDeadline ? html` If it isn't posted by ${new Date(f.roomHostDeadline).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}, another player takes over.` : ''}</div></div>`;
  if (f.canVolunteer) return html`<div class="card highlight" style="margin-top:12px">
    <div class="h2 row" style="gap:8px">${ic('crown')} Who hosts the room?</div>
    <p class="small muted" style="margin-top:6px">Any player can create the private room in the game, and you play in it too. Tap below, then post the Room ID within 10 minutes of the start.</p>
    <button class="btn primary block" id="room-volunteer" style="margin-top:12px">${ic('crown')} I'll host the room</button></div>`;
  return html`<div class="notice" style="margin-top:12px">${ic('bell')}<div class="small"><b>The Room ID will appear here.</b> Keep notifications on: you'll get a loud alert the moment it's posted.
    ${f.volunteerNote && !t.hostId ? html`<div class="tiny faint" style="margin-top:4px">${f.volunteerNote}. At start time, if nobody has, a player is asked to host.</div>` : ''}</div></div>`;
}

// After the game: players report the result themselves.
function reportCard(t, f) {
  if (t.status !== 'active' || !t.room) return '';
  if (f.disputed) return html`<div class="notice warn" style="margin-top:12px">${ic('alert')}<div class="small"><b>The reports don't match.</b> An admin is checking the scoreboards. The prize is paid as soon as it's settled.</div></div>`;
  if (!f.canReport) return '';
  return html`<div class="card" style="margin-top:12px">
    <div class="h2 row" style="gap:8px">${ic('trophy')} Report the result</div>
    <p class="small muted" style="margin-top:6px">${f.myReport ? html`<b>Thanks, your report is in</b> (${f.reports} so far). When another player's matches, the winner is paid. You can send it again to correct it.`
      : html`After the game, upload the final scoreboard and everyone's score. When two reports match, the winner is paid straight away. One report with nobody disagreeing is final after 30 minutes.${f.reports ? html` <b>${f.reports} player${f.reports === 1 ? ' has' : 's have'} reported.</b>` : ''}`}</p>
    <button class="btn ${f.myReport ? 'secondary' : 'primary'} block" id="ffa-report" style="margin-top:12px">${ic('upload')} ${f.myReport ? 'Correct my report' : 'Report the result'}</button></div>`;
}

function ffaSection(t) {
  const live = ['open', 'active'].includes(t.status);
  const room = t.room;
  const f = t.ffa || {};
  const uid = store.get().profile?.id;
  const runs = t.canManage || (f.canPostRoom && f.roomHostId === uid);
  return html`
    ${roomHostCard(t, f, uid)}
    ${room && live ? html`<div class="card highlight" style="margin-top:12px">
      <div class="row between" style="gap:8px"><div class="h2 row" style="gap:8px">${ic('gamepad')} Join the room</div>${room.postedAt ? html`<span class="tiny faint">posted ${new Date(room.postedAt).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}</span>` : ''}</div>
      <div class="room-box" style="margin-top:12px">
        <div class="tiny faint">Room ID</div>
        <div class="row between" style="gap:8px"><span class="room-code">${room.code}</span><button class="btn secondary sm" data-copy-room="${room.code}">${ic('copy')} Copy</button></div>
        ${room.password ? html`<div class="row between" style="gap:8px;margin-top:10px"><span class="small">Password <b class="room-pass">${room.password}</b></span><button class="btn ghost sm" data-copy-room="${room.password}">${ic('copy')} Copy</button></div>` : ''}
        ${room.note ? html`<p class="small" style="margin-top:10px">${ic('info')} ${room.note}</p>` : ''}
      </div>
      ${runs ? '' : html`<ol class="howto">${JOIN_STEPS.map((s) => html`<li>${s}</li>`)}</ol>`}
    </div>` : ''}

    ${runs && live ? html`<div class="card" style="margin-top:12px">
      <div class="h2 row" style="gap:8px">${ic('crown')} You run this room</div>
      ${!room && !t.canManage && f.roomHostDeadline ? html`<div class="notice warn" style="margin-top:10px">${ic('clock')}<div class="small">Post the Room ID by <b>${new Date(f.roomHostDeadline).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}</b>, otherwise hosting passes to another player. You play in the room too.</div></div>` : ''}
      ${room ? '' : html`<ol class="howto">${HOST_STEPS.map((s) => html`<li>${s}</li>`)}</ol>`}
      ${room ? html`<button class="btn secondary block" id="room-edit" style="margin-top:12px">${ic('edit')} Change the Room ID</button>` : ''}
      <form id="ffa-room" style="margin-top:12px" ${room ? 'hidden' : ''}>
        <div class="grid-2"><label class="field" style="margin-top:0"><span class="label">Room ID</span><input class="input" name="code" required minlength="3" maxlength="24" autocomplete="off" spellcheck="false" value="${room?.code || ''}" placeholder="e.g. 24827"></label>
          <label class="field" style="margin-top:0"><span class="label">Password</span><input class="input" name="password" maxlength="24" autocomplete="off" spellcheck="false" value="${room?.password || ''}"></label></div>
        <label class="field"><span class="label">Note for players <span class="faint">(optional)</span></span><input class="input" name="note" maxlength="120" value="${room?.note || ''}" placeholder="e.g. Map: Crash. Starting in 5 minutes."></label>
        ${t.status === 'open' && t.playerCount < 2 ? html`<p class="hint">At least 2 players must join first.</p>` : t.status === 'open' ? html`<p class="hint">Posting the room closes sign-up (${t.playerCount} of ${t.maxPlayers} joined) and alerts every player.</p>` : ''}
        <button class="btn primary block" type="submit" style="margin-top:12px">${ic('bellRing')} ${room ? 'Update room & alert players' : 'Post room & alert players'}</button>
      </form>
      ${!room && !t.canManage ? html`<button class="btn ghost block" id="room-leave" style="margin-top:8px">I can't host</button>` : ''}
      ${t.status === 'active' && t.canManage ? html`<button class="btn primary block" id="ffa-result" style="margin-top:10px">${ic('trophy')} Enter the result</button>
        <p class="hint center">After the game: upload the final scoreboard and each player's score. The winner is paid straight away.${f.reports ? ` Players have sent ${f.reports} report${f.reports === 1 ? '' : 's'}.` : ''}</p>
        ${f.reports ? html`<button class="btn secondary block" id="ffa-reports" style="margin-top:6px">${ic('image')} ${f.disputed ? 'Reports don’t match: compare them' : 'See the players’ reports'}</button>` : ''}` : ''}
    </div>` : ''}

    ${reportCard(t, f)}
    ${t.status === 'finished' && t.hasResult && (t.joined || t.canManage) ? html`<button class="btn secondary block" id="ffa-board" style="margin-top:12px">${ic('image')} See the final scoreboard</button>` : ''}
    ${t.joined && t.status !== 'open' ? html`<a class="row small muted" href="/support?category=tournament&ref=${t.id}" style="gap:6px;justify-content:center;margin-top:12px">${ic('flag')} Report a problem with this cup</a>` : ''}`;
}

function ffaTable(t, rows, uid) {
  if (!rows?.length) return html`<div class="card flat">${empty('users', 'No players yet', 'Players appear here as they join.')}</div>`;
  const label = t.settings?.mode ? (gameInfo(t.game).settings?.modes.find((m) => m.id === t.settings.mode)?.scoreLabel || 'score') : 'score';
  const done = t.status === 'finished';
  const list = done ? [...rows].sort((a, b) => (a.position ?? 99) - (b.position ?? 99)) : rows;
  return html`<div class="list">${list.map((r, i) => html`<div class="list-row ${r.userId === uid ? 'me' : ''}" data-player="${r.userId === uid ? '' : r.userId}">
    <div class="pos num" style="width:22px;text-align:center;font-weight:700">${done ? (r.position === 1 ? ic('crown') : r.position) : i + 1}</div>
    ${dotAvatar(r.userId, r.username, r.avatarUrl, 'sm')}
    <div class="grow" style="min-width:0"><div class="row" style="gap:6px"><span class="ellipsis">${r.userId === uid ? 'You' : r.username}</span>${tierBadge(r.tier)}</div><div class="tiny faint ellipsis">${r.gamertag}</div></div>
    ${r.score != null ? html`<b class="num ${r.position === 1 ? 'brand-text' : ''}">${r.score} <span class="tiny faint">${label}</span></b>` : ''}</div>`)}</div>
    ${done ? '' : html`<p class="tiny faint" style="margin-top:8px">Scores appear when the host enters the result.</p>`}`;
}

function bindFFA(view, t, standings, reload) {
  view.querySelectorAll('[data-copy-room]').forEach((b) => b.addEventListener('click', () => copyText(b.dataset.copyRoom, 'Copied')));
  const form = view.querySelector('#ffa-room');
  view.querySelector('#room-edit')?.addEventListener('click', (e) => { form.hidden = false; e.currentTarget.hidden = true; });
  if (form) form.onsubmit = (e) => {
    e.preventDefault();
    const d = new FormData(form);
    busy(form.querySelector('[type=submit]'), async () => {
      await post(`/tournaments/${t.id}/room`, { code: d.get('code'), password: d.get('password'), note: d.get('note') });
      toast('Room posted. Every player got an alert.', 'ok');
      reload();
    });
  };
  view.querySelector('#ffa-result')?.addEventListener('click', () => resultSheet(t, standings, reload));
  view.querySelector('#ffa-report')?.addEventListener('click', () => resultSheet(t, standings, reload, true));
  view.querySelector('#ffa-reports')?.addEventListener('click', (e) => busy(e.currentTarget, () => reportsSheet(t, standings)));
  view.querySelector('#room-volunteer')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
    await post(`/tournaments/${t.id}/room-host`);
    toast("You're hosting. Create the private room and post the Room ID here.", 'ok');
    reload();
  }));
  view.querySelector('#room-leave')?.addEventListener('click', async (e) => {
    if (!(await confirmSheet({ title: "Can't host?", message: 'Another player will be asked to host the room.', confirm: "I can't host" }))) return;
    busy(e.currentTarget, async () => { await post(`/tournaments/${t.id}/room-host/leave`); toast('Okay. Another player will host.'); reload(); });
  });
  view.querySelector('#ffa-board')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const res = await api('GET', `/tournaments/${t.id}/result-image`, undefined, { raw: true });
    if (!res.ok) throw new Error("Couldn't load the scoreboard");
    const url = URL.createObjectURL(await res.blob());
    sheet(String(html`${sheetHead('Final scoreboard', t.name)}<img src="${url}" alt="Final scoreboard" style="width:100%;border-radius:12px;margin-top:8px">`), { label: 'Scoreboard' });
  }));
}

// The players' reports side by side (cup host and admins), to settle a disagreement.
async function reportsSheet(t, players) {
  const { reports } = await get(`/tournaments/${t.id}/reports`);
  const nameOf = (id) => players.find((p) => p.userId === id)?.username || 'Player';
  sheet(String(html`${sheetHead('Players’ reports', 'Compare the scoreboards, then enter the final result')}
    <div class="stack">${reports.map((r) => html`<div class="card flat">
      <div class="row between" style="gap:8px"><b>${r.username}</b><span class="tiny faint">${timeAgo(r.createdAt)}</span></div>
      <div class="small" style="margin-top:4px">Says <b>${r.winnerName}</b> won · ${Object.entries(r.scores || {}).sort((a, b) => b[1] - a[1]).map(([id, sc]) => `${nameOf(id)} ${sc}`).join(' · ')}</div>
      <button class="btn ghost sm" style="margin-top:8px" data-report-img="${r.userId}">${ic('image')} Scoreboard</button>
      <div data-img-box="${r.userId}"></div></div>`)}</div>`), {
    label: 'Players’ reports',
    onMount(root) {
      root.querySelectorAll('[data-report-img]').forEach((b) => (b.onclick = () => busy(b, async () => {
        const res = await api('GET', `/tournaments/${t.id}/reports/${b.dataset.reportImg}/image`, undefined, { raw: true });
        if (!res.ok) throw new Error("Couldn't load the scoreboard");
        root.querySelector(`[data-img-box="${b.dataset.reportImg}"]`).innerHTML = `<img src="${URL.createObjectURL(await res.blob())}" alt="Scoreboard" style="width:100%;border-radius:12px;margin-top:8px">`;
        b.remove();
      })));
    },
  });
}

function resultSheet(t, players, reload, asPlayer = false) {
  const spec = gameInfo(t.game).settings;
  const label = spec?.modes.find((m) => m.id === t.settings?.mode)?.scoreLabel || 'score';
  const limit = t.settings?.scoreLimit || 999;
  sheet(String(html`${sheetHead(asPlayer ? 'Report the result' : 'Enter the result', asPlayer ? 'Copy the scores exactly from the scoreboard' : 'Players can see the scoreboard you upload')}
    <form id="ffa-res">
      <label class="dropzone" style="margin-top:4px"><input type="file" accept="image/png,image/jpeg,image/webp" name="image" class="sr-only" required>
        <span id="res-drop">${ic('upload')}<b>Final scoreboard screenshot</b><span class="small faint">Showing every player's name and ${label}</span></span></label>
      <div class="field"><span class="label">Each player's ${label}</span>
        <div class="list">${players.map((p) => html`<div class="list-row">${avatar(p.username, p.avatarUrl, 'sm')}
          <div class="grow" style="min-width:0"><div class="ellipsis">${p.username}</div><div class="tiny faint ellipsis">${p.gamertag}</div></div>
          <input class="input num" style="width:84px;text-align:center" type="number" inputmode="numeric" min="0" max="${limit}" value="0" data-score="${p.userId}" aria-label="${p.username} ${label}"></div>`)}</div></div>
      <label class="field"><span class="label">Winner</span><select class="select" name="winner">${players.map((p) => html`<option value="${p.userId}">${p.username}</option>`)}</select>
        <span class="hint">Picked automatically from the highest score. Only change it after a tiebreak.</span></label>
      ${asPlayer ? html`<div class="notice" style="margin-top:12px">${ic('info')}<div class="small">When another player's report matches yours, the winner is paid. If they don't match, an admin checks the screenshots. False reports can get you banned.</div></div>
      <div class="sheet-actions"><button class="btn primary block" type="submit">${ic('upload')} Send my report</button></div>`
      : html`<div class="notice warn" style="margin-top:12px">${ic('alert')}<div class="small">This pays the prize straight away and can't be undone. Check the scores against the screenshot.</div></div>
      <div class="sheet-actions"><button class="btn primary block" type="submit">${ic('trophy')} Submit & pay the winner</button></div>`}
    </form>`), {
    label: 'Enter the result',
    onMount(root, close) {
      const f = root.querySelector('#ffa-res');
      const inputs = [...root.querySelectorAll('[data-score]')];
      const auto = () => { const top = inputs.reduce((a, b) => (+b.value > +a.value ? b : a)); f.winner.value = top.dataset.score; };
      inputs.forEach((i) => i.addEventListener('input', auto));
      f.image.onchange = () => { const file = f.image.files[0]; if (file) root.querySelector('#res-drop').innerHTML = `<img src="${URL.createObjectURL(file)}" alt="Scoreboard">`; };
      f.onsubmit = (e) => {
        e.preventDefault();
        const scores = Object.fromEntries(inputs.map((i) => [i.dataset.score, Math.max(0, parseInt(i.value, 10) || 0)]));
        const winner = players.find((p) => p.userId === f.winner.value);
        busy(f.querySelector('[type=submit]'), async () => {
          if (!asPlayer && !(await confirmSheet({ title: `${winner.username} wins?`, message: `${winner.username} gets the prize with ${scores[winner.userId]} ${label}. This can't be undone.`, confirm: 'Yes, pay the winner' }))) return;
          const fd = new FormData();
          fd.append('image', await shrinkScreenshot(f.image.files[0]), 'scoreboard.jpg');
          fd.append('result', JSON.stringify({ scores, winner: winner.userId }));
          const { outcome } = await upload(`/tournaments/${t.id}/result`, fd);
          close();
          if (outcome === 'waiting') toast('Report sent. The winner is paid when another player confirms it (or in 30 minutes).', 'ok');
          else if (outcome === 'disputed') toast("Your report doesn't match another player's. An admin will check the scoreboards.", 'info');
          else toast(`${winner.username} wins! The prize has been paid.`, 'ok');
          reload();
        });
      };
    },
  });
}
