import { get, post } from '../api.js';
import { store, gameName } from '../store.js';
import { html, ic, money, sym, avatar, timeAgo, sheet, sheetHead, busy, toast, empty, skeleton, confirmSheet, sectionError } from '../ui.js';
import { sk } from '../skeletons.js';
import { matchHero, matchRow, gameChips, hasGameProfile } from '../components.js';
import { gameIdSheet } from '../gameid.js';
import { needsConsent, consentGate } from '../consent.js';
import { navigate } from '../router.js';
import { refreshProfile, refreshCurrent } from '../app.js';
import * as rt from '../realtime.js';
import { sponsorButton, bindSponsorButtons } from '../sponsor.js';
import { settingsPicker, bindSettingsPicker } from '../roomsettings.js';
import { dotAvatar, onlineDots } from '../social.js';
import { myTeams, sizesFor, sizeLabel, lineupPicker, bindLineupPicker, lineupSheet } from '../teams.js';

const WIN_PCT = 80;
const QUICK = { NGN: [500, 1000, 2000, 5000], GHS: [10, 20, 50, 100] };

export default async function play(view, { query }) {
  let tab = query.tab === 'mine' ? 'mine' : 'open';
  let filter = '';

  view.innerHTML = String(html`<div class="page">
    <div class="row between">
      <div><div class="h1">${store.get().stakingEnabled ? 'Play 1v1' : store.get().bountyEnabled ? '1v1 & Bounties' : 'Friendly 1v1'}</div><div class="muted small" style="margin-top:4px">${store.get().stakingEnabled ? `Stake, play, upload the result. Winner takes ${WIN_PCT}%.` : store.get().bountyEnabled ? 'Free friendlies, or post a bounty: anyone who beats you takes it. Accepting is always free.' : 'Free 1v1 matches. Challenge a player, play, upload the result.'}</div></div>
    </div>
    <button class="btn primary block" style="margin-top:16px" id="new">${ic('plus')} Post a challenge</button>
    <a class="row small" href="/teams" style="gap:6px;justify-content:center;margin-top:10px">${ic('users')} Teams: 2v2 to 5v5</a>
    <div class="seg" style="margin-top:20px" role="tablist">
      <button role="tab" data-tab="open">Open challenges</button>
      <button role="tab" data-tab="mine">My matches</button>
    </div>
    <div id="body" style="margin-top:16px"></div>
  </div>`);

  const body = view.querySelector('#body');
  view.querySelector('#new').onclick = () => createChallenge(() => { tab = 'open'; draw(); });
  view.querySelectorAll('[data-tab]').forEach((b) => (b.onclick = () => { tab = b.dataset.tab; draw(); }));

  async function draw() {
    view.querySelectorAll('[data-tab]').forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
    body.innerHTML = String(tab === 'open' ? sk.lobby() : sk.matchList());
    try {
      if (tab === 'open') await drawOpen(); else await drawMine();
    } catch (e) {
      sectionError(body, e.message, draw);
    }
  }

  async function drawOpen() {
    const { challenges } = await get('/lobby');
    const uid = store.get().profile.id;
    const list = challenges.filter((c) => !filter || c.game === filter);
    setTimeout(() => onlineDots(body), 0); // green dot on players who are online
    body.innerHTML = String(html`${gameChips(filter, { all: true })}
      <div style="margin-top:14px">${list.length ? html`<div class="list">${list.map((c) => html`
        <div class="list-row">
          ${dotAvatar(c.creatorId, c.creatorName, c.creatorAvatar, c.creatorId === uid ? 'me' : '')}
          <div class="grow">
            <div class="h3 ellipsis">${c.creatorId === uid ? 'Your challenge' : c.teamSize > 1 ? c.teamName : c.creatorName}</div>
            <div class="small muted ellipsis">${c.teamSize > 1 ? html`<b class="brand-text">${sizeLabel(c.teamSize)}</b> · ` : ''}${c.amount ? '' : 'Friendly · '}${c.gameName} · ${c.teamSize > 1 ? (c.lineup || []).map((p) => p.username).join(', ') : c.creatorTag || '—'} · ${timeAgo(c.createdAt)}</div>
            ${c.settingsSummary ? html`<div class="tiny brand-text ellipsis" style="margin-top:2px">${ic('target')} ${c.settingsSummary}</div>` : ''}
          </div>
          ${c.amount ? html`<div style="text-align:right">${c.kind === 'bounty' ? html`
            <span class="badge brand">${ic('zap')}Bounty</span>
            <div class="h3 num brand-text" style="margin-top:4px">${money(c.prize + (c.sponsorPot || 0), c.currency)}</div>
            <div class="tiny muted">${c.sponsorPot ? html`incl. ${money(c.sponsorPot, c.currency)} from sponsors` : 'free to accept'}</div>
            ${c.creatorId !== uid ? html`<div style="margin-top:6px">${sponsorButton(c.id, 'Sponsor')}</div>` : ''}` : html`
            <div class="h3 num">${money(c.amount, c.currency)}</div>
            <div class="tiny brand-text">Win ${money(c.prize, c.currency)}</div>`}
          </div>` : ''}
          ${c.creatorId === uid
            ? html`<button class="btn danger sm" data-cancel="${c.id}" aria-label="Cancel challenge">${ic('x')}</button>`
            : html`<button class="btn primary sm" data-accept="${c.id}">Accept</button>`}
        </div>`)}</div>`
      : html`<div class="card flat">${empty('swords', 'No open challenges', filter ? 'No challenges for this game yet. Post one and others can accept it.' : 'Be the first: post a challenge and wait for an opponent.')}</div>`}</div>`);

    body.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => { filter = b.dataset.game; drawOpen(); }));
    body.querySelectorAll('[data-accept]').forEach((b) => (b.onclick = () => accept(challenges.find((c) => c.id === b.dataset.accept), b)));
    bindSponsorButtons(body, (id) => { const c = challenges.find((x) => x.id === id); return { currency: c.currency, pot: c.sponsorPot, players: c.teamSize > 1 ? c.teamName : c.creatorName + "'s bounty" }; }, drawOpen);
    body.querySelectorAll('[data-cancel]').forEach((b) => (b.onclick = async () => {
      const c = challenges.find((x) => x.id === b.dataset.cancel);
      const msg = c?.kind === 'bounty' ? 'Your bounty and the hosting fee go straight back to your wallet.' : c?.amount ? 'Your stake goes straight back to your wallet.' : 'Nobody has accepted yet.';
      if (!(await confirmSheet({ title: 'Cancel challenge?', message: msg, confirm: 'Cancel challenge', danger: true }))) return;
      busy(b, async () => { await post('/lobby/delete', { challengeId: b.dataset.cancel }); toast(c?.amount ? 'Challenge cancelled. Money refunded.' : 'Challenge cancelled.'); refreshProfile(); drawOpen(); });
    }));
  }

  async function drawMine() {
    const { matches } = await get('/matches/mine');
    const active = matches.filter((m) => ['ready', 'submitted', 'disputed', 'review'].includes(m.status));
    const done = matches.filter((m) => !active.includes(m));
    body.innerHTML = String(html`
      ${active.length ? html`<div class="stack">${active.map(matchHero)}</div>` : ''}
      <div class="section-head" style="margin-top:${active.length ? 24 : 0}px"><h2 class="h2">History</h2></div>
      ${done.length ? html`<div class="list">${done.map(matchRow)}</div>`
        : html`<div class="card flat">${empty('clock', 'No matches yet', 'Your finished matches and results will show here.')}</div>`}`);
  }

  async function accept(c, btn) {
    const profile = store.get().profile;
    if (c.teamSize > 1) return acceptTeam(c, btn);
    if (!c.amount) return acceptFree(c, btn);
    if (c.kind === 'bounty') return acceptBounty(c, btn);
    if (needsConsent(profile)) return consentGate(profile, () => refreshProfile());
    if (!hasGameProfile(c.game)) return gameIdSheet(c.game, () => accept(c, btn));
    if (profile.balance < c.amount) {
      toast(`You need ${money(c.amount, c.currency)} to accept. Top up your wallet first.`, 'info');
      return navigate('/wallet?deposit=' + Math.ceil((c.amount - profile.balance) / 100));
    }
    const ok = await confirmSheet({
      title: `Accept ${money(c.amount, c.currency)} challenge?`,
      message: `You and ${c.creatorName} each stake ${money(c.amount, c.currency)}. The winner gets ${money(c.prize, c.currency)}. Play ${gameName(c.game)} within 3 hours and upload the final result screen showing both names.`,
      confirm: 'Accept & lock stake',
    });
    if (!ok) return;
    busy(btn, async () => {
      const { matchId } = await post('/lobby/accept', { challengeId: c.id });
      toast("Challenge accepted. It's game time!", 'ok');
      refreshProfile();
      refreshCurrent();
      navigate('/match/' + matchId);
    });
  }

  // Bounty: free to accept. Beat the host and the bounty is yours.
  async function acceptBounty(c, btn) {
    const profile = store.get().profile;
    if (needsConsent(profile)) return consentGate(profile, () => refreshProfile());
    if (!hasGameProfile(c.game)) return gameIdSheet(c.game, () => acceptBounty(c, btn));
    const ok = await confirmSheet({
      title: `Take on ${c.creatorName}'s bounty?`,
      message: `Free to accept. Beat ${c.creatorName} at ${gameName(c.game)} and ${money(c.prize, c.currency)} is yours${profile.currency !== c.currency ? ` (paid in ${profile.currency} at the market rate)` : ''}. Lose or draw and nothing is taken from you. Play within 3 hours and upload the final result screen showing both names.${c.settingsSummary ? ` Settings: ${c.settingsSummary}.` : ''}`,
      confirm: 'Accept bounty',
    });
    if (!ok) return;
    busy(btn, async () => {
      const { matchId } = await post('/lobby/accept', { challengeId: c.id });
      toast("Bounty accepted. It's game time!", 'ok');
      refreshCurrent();
      navigate('/match/' + matchId);
    });
  }

  // Team challenge: pick my line-up (saved team or quick team), then accept.
  async function acceptTeam(c, btn) {
    const profile = store.get().profile;
    if (c.amount && needsConsent(profile)) return consentGate(profile, () => refreshProfile());
    if (!hasGameProfile(c.game)) return gameIdSheet(c.game, () => acceptTeam(c, btn));
    const pick = await lineupSheet({
      game: c.game, size: c.teamSize, title: `Play ${c.teamName} (${sizeLabel(c.teamSize)})`,
      sub: c.amount ? `Beat them and your team splits ${money(c.prize, c.currency)}. Free to accept.` : 'A free friendly team match. Play within 3 hours.',
      confirm: 'Accept with this line-up',
    });
    if (!pick) return;
    busy(btn, async () => {
      const { matchId } = await post('/lobby/accept', { challengeId: c.id, teamId: pick.teamId, lineup: pick.lineup });
      toast("Team match on! Your players got a notification.", 'ok');
      refreshCurrent();
      navigate('/match/' + matchId);
    });
  }

  async function acceptFree(c, btn) {
    if (!hasGameProfile(c.game)) return gameIdSheet(c.game, () => acceptFree(c, btn));
    const ok = await confirmSheet({
      title: `Play ${c.creatorName}?`,
      message: `A free friendly match. Play ${gameName(c.game)} within 3 hours and upload the final result screen showing both names.${c.settingsSummary ? ` Settings: ${c.settingsSummary}.` : ''}`,
      confirm: 'Accept challenge',
    });
    if (!ok) return;
    busy(btn, async () => {
      const { matchId } = await post('/lobby/accept', { challengeId: c.id });
      toast("Challenge accepted. It's game time!", 'ok');
      refreshCurrent();
      navigate('/match/' + matchId);
    });
  }

  // Live lobby updates refresh quietly; a failed refresh keeps the current list.
  const refreshOpen = () => tab === 'open' && drawOpen().catch(() => {});
  const offA = rt.on('lobby_new_challenge', refreshOpen);
  const offB = rt.on('lobby_challenge_removed', refreshOpen);
  await draw();
  return () => { offA(); offB(); };
}

function createChallenge(onDone) {
  if (!store.get().stakingEnabled) return store.get().bountyEnabled ? createFreeOrBounty(onDone) : createFreeChallenge(onDone);
  const profile = store.get().profile;
  if (needsConsent(profile)) return consentGate(profile, () => refreshProfile());
  const cur = profile.currency;
  const games = store.get().games;
  let game = profile.gameProfiles[0]?.game || games[0].id;
  let amount = QUICK[cur][1];

  sheet(String(html`${sheetHead('Post a challenge', 'Your stake is held safely until the match is settled')}
    <form id="cc">
      <span class="label">Game</span>
      <div id="games">${gameChips(game)}</div>
      <div class="field" style="margin-top:18px"><span class="label">Your stake</span>
        <div class="input-money"><span class="cur">${sym(cur)}</span><input class="input num" name="amount" inputmode="numeric" pattern="[0-9]*" value="${amount}" aria-label="Stake amount"></div>
        <div class="chips" style="margin-top:10px">${QUICK[cur].map((q) => html`<button type="button" class="chip" data-q="${q}">${money(q * 100, cur)}</button>`)}</div>
      </div>
      <div class="card flat" style="margin-top:18px" id="summary"></div>
      <ul class="checklist" style="margin-top:16px">
        <li class="ok">${ic('check')}<span>Play a <b>1v1 against a real player</b> (not vs AI, bots or a scenario)</span></li>
        <li class="ok">${ic('check')}<span>Upload the <b>final result screen</b> showing both names within 3 hours</span></li>
        <li class="ok">${ic('check')}<span>Your opponent has 15 minutes to dispute, then you're paid automatically</span></li>
      </ul>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Post challenge</button></div>
    </form>`), {
    label: 'Post a challenge',
    onMount(root, close) {
      const input = root.querySelector('[name=amount]');
      const summary = root.querySelector('#summary');
      const update = () => {
        amount = Math.max(0, parseInt(input.value.replace(/\D/g, ''), 10) || 0);
        const stake = amount * 100;
        summary.innerHTML = String(html`
          <div class="row between small"><span class="muted">You stake</span><b class="num">${money(stake, cur)}</b></div>
          <div class="row between small" style="margin-top:6px"><span class="muted">Opponent stakes</span><b class="num">${money(stake, cur)}</b></div>
          <div class="divider" style="margin:10px 0"></div>
          <div class="row between"><span>Winner gets</span><b class="h3 num brand-text">${money(Math.floor(stake * 2 * WIN_PCT / 100), cur)}</b></div>
          <div class="tiny faint" style="margin-top:6px">Draw = both stakes refunded. Platform fee ${100 - WIN_PCT}% of the pot.</div>`);
      };
      const bindGames = () => root.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => {
        game = b.dataset.game;
        root.querySelector('#games').innerHTML = String(gameChips(game));
        bindGames();
      }));
      bindGames();
      input.oninput = update;
      root.querySelectorAll('[data-q]').forEach((b) => (b.onclick = () => { input.value = b.dataset.q; update(); }));
      update();
      root.querySelector('#cc').onsubmit = (e) => {
        e.preventDefault();
        if (!hasGameProfile(game)) { close(); return gameIdSheet(game, () => createChallenge(onDone)); }
        if (profile.balance < amount * 100) {
          close();
          toast('Not enough balance for this stake. Top up first.', 'info');
          return navigate('/wallet?deposit=' + amount);
        }
        busy(e.target.querySelector('[type=submit]'), async () => {
          await post('/lobby/create', { game, amount: amount * 100 });
          close();
          toast('Challenge posted. We’ll notify you when someone accepts.');
          refreshProfile();
          onDone();
        });
      };
    },
  });
}

// Friendly (free) or Bounty (only the host puts up a prize; accepting is free).
const BOUNTY_QUICK = { NGN: [500, 1000, 2000, 5000], GHS: [5, 10, 20, 50] };
function createFreeOrBounty(onDone) {
  const profile = store.get().profile;
  const games = store.get().games;
  const cur = profile.currency;
  const feePct = store.get().hostFeePercent;
  let game = profile.gameProfiles[0]?.game || games[0].id;
  let kind = 'friendly';
  let amount = BOUNTY_QUICK[cur][1];

  sheet(String(html`${sheetHead('Post a challenge', 'A free friendly, or a bounty for anyone who can beat you')}
    <form id="cc">
      <span class="label">Game</span>
      <div id="games">${gameChips(game)}</div>
      <div id="size-slot"></div>
      <div id="team-slot"></div>
      <div id="settings-slot">${settingsPicker(game, '1v1')}</div>
      <div class="field" style="margin-top:18px"><span class="label">Type</span>
        <div class="seg" id="kind"><button type="button" data-k="friendly" class="active">Friendly</button><button type="button" data-k="bounty">${ic('zap')} Bounty</button></div></div>
      <div id="bounty-box" hidden>
        <div class="field" style="margin-top:14px"><span class="label">Bounty (your prize for the winner)</span>
          <div class="input-money"><span class="cur">${sym(cur)}</span><input class="input num" name="amount" inputmode="numeric" pattern="[0-9]*" value="${amount}" aria-label="Bounty amount"></div>
          <div class="chips" style="margin-top:10px">${BOUNTY_QUICK[cur].map((q) => html`<button type="button" class="chip" data-q="${q}">${money(q * 100, cur)}</button>`)}</div>
        </div>
        <div class="card flat" style="margin-top:14px" id="summary"></div>
      </div>
      <ul class="checklist" style="margin-top:16px" id="rules"></ul>
      <div class="sheet-actions"><button class="btn primary block" type="submit" id="go">Post challenge</button></div>
    </form>`), {
    label: 'Post a challenge',
    onMount(root, close) {
      const input = root.querySelector('[name=amount]');
      const summary = root.querySelector('#summary');
      const rules = root.querySelector('#rules');
      const update = () => {
        amount = Math.max(0, parseInt(input.value.replace(/\D/g, ''), 10) || 0);
        const prize = amount * 100;
        const fee = Math.ceil(prize * feePct / 100);
        root.querySelector('#bounty-box').hidden = kind !== 'bounty';
        root.querySelector('#go').textContent = kind === 'bounty' ? `Post bounty · ${money(prize + fee, cur)}` : 'Post challenge';
        if (size > 1) {
          rules.innerHTML = String(html`
            <li class="ok">${ic('check')}<span>Play a <b>${sizeLabel(size)} against another team</b> of real players (not bots)</span></li>
            <li class="ok">${ic('check')}<span>Any player in your line-up uploads the <b>final scoreboard</b> showing both teams within 3 hours</span></li>
            <li class="ok">${ic('check')}<span>${kind === 'bounty' ? 'If they beat you, their players <b>split the bounty</b> equally. Win or draw and it comes back to you.' : 'The other captain has 15 minutes to dispute, then the result is final'}</span></li>`);
        } else rules.innerHTML = String(kind === 'bounty' ? html`
          <li class="ok">${ic('check')}<span>Anyone can accept <b>for free</b>. If they beat you, they take the bounty.</span></li>
          <li class="ok">${ic('check')}<span>If you win or draw, your bounty <b>comes back to you</b>. Others can <b>sponsor</b> your bounty: the winner of the match gets the sponsors' money.</span></li>
          <li class="ok">${ic('check')}<span>The ${feePct}% hosting fee is kept only if the match is played. Cancelled or expired bounties are refunded in full.</span></li>
          <li class="ok">${ic('check')}<span>Upload the <b>final result screen</b> showing both names within 3 hours</span></li>` : html`
          <li class="ok">${ic('check')}<span>Play a <b>1v1 against a real player</b> (not vs AI, bots or a scenario)</span></li>
          <li class="ok">${ic('check')}<span>Upload the <b>final result screen</b> showing both names within 3 hours</span></li>
          <li class="ok">${ic('check')}<span>Your opponent has 15 minutes to dispute, then the result is final</span></li>`);
        summary.innerHTML = String(html`
          <div class="row between small"><span class="muted">Bounty for the winner</span><b class="num">${money(prize, cur)}</b></div>
          <div class="row between small" style="margin-top:6px"><span class="muted">Hosting fee (${feePct}%)</span><b class="num">${money(fee, cur)}</b></div>
          <div class="divider" style="margin:10px 0"></div>
          <div class="row between"><span>Taken from your wallet now</span><b class="h3 num">${money(prize + fee, cur)}</b></div>
          <div class="tiny faint" style="margin-top:6px">Win or draw: ${money(prize, cur)} returns to you. Lose: your challenger gets it.</div>`);
      };
      let readSettings = bindSettingsPicker(root, game);
      let size = 1, teams = [], readLineup = () => ({ teamId: '', lineup: [] });
      myTeams().then((t) => { teams = t; });
      // 1v1 or a team size the game supports; team sizes show the line-up picker.
      const drawSize = () => {
        const sizes = sizesFor(game);
        if (!sizes.includes(size)) size = 1;
        root.querySelector('#size-slot').innerHTML = sizes.length ? String(html`<div class="field" style="margin-top:16px"><span class="label">Match size</span>
          <div class="seg">${[1, ...sizes].map((n) => html`<button type="button" data-size="${n}" class="${n === size ? 'active' : ''}">${sizeLabel(n)}</button>`)}</div></div>`) : '';
        root.querySelectorAll('[data-size]').forEach((b) => (b.onclick = async () => { size = +b.dataset.size; teams = await myTeams(); drawSize(); update(); }));
        root.querySelector('#team-slot').innerHTML = size > 1 ? String(html`<div class="field"><span class="label">Your team</span>${lineupPicker(game, size, teams)}</div>`) : '';
        readLineup = size > 1 ? bindLineupPicker(root, game, teams) : () => ({ teamId: '', lineup: [] });
        root.querySelector('#settings-slot').innerHTML = String(settingsPicker(game, size > 1 ? sizeLabel(size) : '1v1'));
        readSettings = bindSettingsPicker(root, game);
      };
      drawSize();
      const bindGames = () => root.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => {
        game = b.dataset.game;
        root.querySelector('#games').innerHTML = String(gameChips(game));
        drawSize();
        bindGames();
      }));
      bindGames();
      root.querySelectorAll('[data-k]').forEach((b) => (b.onclick = () => {
        kind = b.dataset.k;
        root.querySelectorAll('[data-k]').forEach((x) => x.classList.toggle('active', x === b));
        update();
      }));
      input.oninput = update;
      root.querySelectorAll('[data-q]').forEach((b) => (b.onclick = () => { input.value = b.dataset.q; update(); }));
      update();
      root.querySelector('#cc').onsubmit = (e) => {
        e.preventDefault();
        if (kind === 'bounty' && needsConsent(profile)) { close(); return consentGate(profile, () => refreshProfile()); }
        if (!hasGameProfile(game)) { close(); return gameIdSheet(game, () => createFreeOrBounty(onDone)); }
        const total = kind === 'bounty' ? amount * 100 + Math.ceil(amount * 100 * feePct / 100) : 0;
        if (total > profile.balance) {
          close();
          toast(`You need ${money(total, cur)} in your wallet to post this bounty.`, 'info');
          return navigate('/wallet?deposit=' + Math.ceil((total - profile.balance) / 100));
        }
        busy(e.target.querySelector('[type=submit]'), async () => {
          const settings = readSettings();
          const team = size > 1 ? { teamSize: size, ...readLineup() } : {};
          await post('/lobby/create', kind === 'bounty' ? { game, amount: amount * 100, kind: 'bounty', settings, ...team } : { game, amount: 0, settings, ...team });
          close();
          toast(kind === 'bounty' ? 'Bounty posted. We’ll notify you when someone takes it on.' : 'Challenge posted. We’ll notify you when someone accepts.');
          refreshProfile();
          onDone();
        });
      };
    },
  });
}

// Free friendly challenge (staking is off until CrestArena is licensed).
function createFreeChallenge(onDone) {
  const profile = store.get().profile;
  const games = store.get().games;
  let game = profile.gameProfiles[0]?.game || games[0].id;

  sheet(String(html`${sheetHead('Post a challenge', 'A free friendly match against another player')}
    <form id="cc">
      <span class="label">Game</span>
      <div id="games">${gameChips(game)}</div>
      <ul class="checklist" style="margin-top:18px">
        <li class="ok">${ic('check')}<span>Play a <b>1v1 against a real player</b> (not vs AI, bots or a scenario)</span></li>
        <li class="ok">${ic('check')}<span>Upload the <b>final result screen</b> showing both names within 3 hours</span></li>
        <li class="ok">${ic('check')}<span>Your opponent has 15 minutes to dispute, then the result is final</span></li>
      </ul>
      <div class="sheet-actions"><button class="btn primary block" type="submit">Post challenge</button></div>
    </form>`), {
    label: 'Post a challenge',
    onMount(root, close) {
      const bindGames = () => root.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => {
        game = b.dataset.game;
        root.querySelector('#games').innerHTML = String(gameChips(game));
        bindGames();
      }));
      bindGames();
      root.querySelector('#cc').onsubmit = (e) => {
        e.preventDefault();
        if (!hasGameProfile(game)) { close(); return gameIdSheet(game, () => createFreeChallenge(onDone)); }
        busy(e.target.querySelector('[type=submit]'), async () => {
          await post('/lobby/create', { game, amount: 0 });
          close();
          toast('Challenge posted. We’ll notify you when someone accepts.');
          onDone();
        });
      };
    },
  });
}
