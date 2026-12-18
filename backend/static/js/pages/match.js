import { get, post, upload } from '../api.js';
import { store, gameName, gameInfo, resultScreen, can } from '../store.js';
import { html, ic, money, avatar, statusBadge, scoreLine, timeLeft, sheet, sheetHead, busy, toast, skeleton, empty, confirmSheet, copyText } from '../ui.js';
import { refreshProfile, refreshCurrent } from '../app.js';
import { loadEvidence, evidenceGallery, bindEvidence } from '../components.js';
import { tipButton, bindTipButtons } from '../tips.js';
import { roomSlot, mountRoom } from '../room.js';
import { chatSlot, mountChat } from '../chat.js';
import { settingsBox } from '../roomsettings.js';
import { lineupsBlock } from '../teams.js';
import * as rt from '../realtime.js';
import { sponsorButton, bindSponsorButtons } from '../sponsor.js';

const STEPS = ['Play', 'Result sent', 'Check', 'Final'];
const stepIndex = { ready: 0, submitted: 1, disputed: 2, review: 2, confirmed: 3, void: 3 };

export default async function matchPage(view, { id }) {
  // The router already shows this page's skeleton.
  let m;
  let scrolled = false;

  async function load() {
    try {
      ({ match: m } = await get('/matches/' + encodeURIComponent(id)));
    } catch (e) {
      view.innerHTML = String(html`<div class="page">${empty('alert', 'Match not found', e.message, html`<a class="btn secondary" href="/play">Back to Play</a>`)}</div>`);
      return;
    }
    draw();
  }

  function draw() {
    const uid = store.get().profile.id;
    const captain = uid === m.homeId || uid === m.awayId;
    // Team matches: line-up players act for their side too (room, chat, upload).
    const sideOf = (id) => (id === m.homeId || (m.homeLineup || []).some((p) => p.userId === id) ? 'home'
      : id === m.awayId || (m.awayLineup || []).some((p) => p.userId === id) ? 'away' : '');
    const mySide = sideOf(uid);
    const mine = !!mySide;
    const team = m.teamSize > 1;
    const opp = mySide === 'away' ? { name: team ? m.homeTeam : m.homeName, tag: m.homeTag } : { name: team ? m.awayTeam : m.awayName, tag: m.awayTag };
    m._captain = captain; m._side = mySide; m._submitSide = sideOf(m.submittedBy);
    const step = stepIndex[m.status] ?? 0;
    const bounty = m.escrowKind === 'bounty';
    const prize = m.kind === 'p2p' ? (bounty ? m.stake : Math.floor((m.pool * 80) / 100)) : 0;
    // Players and their team-mates can't sponsor their own match.
    const playing = [m.homeId, m.awayId, ...(m.homeLineup || []).map((p) => p.userId), ...(m.awayLineup || []).map((p) => p.userId)].includes(uid);

    view.innerHTML = String(html`<div class="page">
      <a href="${m.kind === 'p2p' ? (mine ? '/play?tab=mine' : '/play') : '/tournaments/' + m.tournamentId}" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}${m.kind === 'p2p' ? (mine ? 'My matches' : 'Play') : m.tournamentName}</a>

      <div class="card pad-lg">
        <div class="row between">
          <span class="eyebrow">${m.kind === 'p2p' ? (team ? `${m.teamSize}v${m.teamSize}` : '1v1') : m.thirdPlace ? '3rd-place match' : 'Round ' + m.round} · ${gameName(m.game)}</span>
          ${statusBadge(m.status, !mine)}
        </div>
        <div class="versus" style="margin:22px 0 18px">
          <div class="side ${m.winnerId === m.homeId ? 'winner' : ''}" data-player="${m.homeId === uid ? '' : m.homeId}">${avatar(m.homeName, m.homeAvatar, 'lg ' + (m.homeId === uid ? 'me' : ''))}
            <div class="name ellipsis">${team ? m.homeTeam : m.homeId === uid ? 'You' : m.homeName}</div><div class="tag ellipsis">${team ? 'captain ' + m.homeName : m.homeTag}</div></div>
          <div class="mid">${scoreLine(m)}</div>
          <div class="side ${m.winnerId === m.awayId ? 'winner' : ''}" data-player="${m.awayId === uid ? '' : m.awayId}">${avatar(m.awayName, m.awayAvatar, 'lg ' + (m.awayId === uid ? 'me' : ''))}
            <div class="name ellipsis">${team ? m.awayTeam : m.awayId === uid ? 'You' : m.awayName}</div><div class="tag ellipsis">${team ? 'captain ' + m.awayName : m.awayTag}</div></div>
        </div>
        ${lineupsBlock(m, uid)}
        ${m.status !== 'void' ? html`<div class="steps" aria-label="Match progress">${STEPS.map((s, i) => html`<div class="step ${i < step ? 'done' : i === step ? (m.status === 'confirmed' ? 'done' : 'now') : ''}">${s}</div>`)}</div>` : ''}
      </div>

      ${m.settings ? html`<section class="section">${settingsBox(m.game, m.settings)}</section>` : ''}
      ${mine && m.status === 'ready' && m.awayId ? roomSlot(m) : ''}
      ${showChat(m, mine) ? chatSlot(m) : ''}
      <section class="section" id="action">${mine ? actionArea(m, uid, opp) : spectatorNote(m)}</section>
      ${(mine || can('disputes')) && m.status !== 'ready' ? html`<section class="section"><div class="section-head"><h2 class="h2">Screenshots</h2></div><div id="evidence">${skeleton(90)}</div></section>` : ''}

      <section class="section">
        <div class="list">
          ${m.kind === 'p2p' && m.stake > 0 && bounty ? html`
            <div class="list-row"><div class="icon-tile brand">${ic('zap')}</div><div class="grow muted">Bounty by ${m.homeId === uid ? 'you' : m.homeName}</div><b class="num brand-text">${money(prize, m.currency)}</b></div>
            <div class="list-row"><div class="icon-tile">${ic('info')}</div><div class="grow small muted">${m.awayId === uid ? 'Win and the bounty is yours. Lose or draw and it goes back to the host.' : m.homeId === uid ? 'If your challenger wins they take the bounty; otherwise it comes back to you.' : 'If the challenger wins they take the bounty; otherwise it goes back to the host.'}</div></div>
            ${m.sponsorPot ? html`<div class="list-row"><div class="icon-tile brand">${ic('users')}</div><div class="grow"><div class="muted">From sponsors · to the winner</div>
              <div class="tiny faint ellipsis">${(m.sponsors || []).map((s) => s.name).join(', ')}</div></div><b class="num brand-text">${money(m.sponsorPot, m.currency)}</b></div>` : ''}
            ${m.status === 'ready' && !playing ? html`<div class="list-row"><div class="icon-tile">${ic('plus')}</div><div class="grow"><div>Add to the prize</div><div class="small muted">Sponsor this match. The winner gets it.</div></div>${sponsorButton(m.id, 'Sponsor')}</div>` : ''}`
          : m.kind === 'p2p' && m.stake > 0 ? html`
            <div class="list-row"><div class="icon-tile">${ic('coins')}</div><div class="grow muted">Stake (each)</div><b class="num">${money(m.stake, m.currency)}</b></div>
            <div class="list-row"><div class="icon-tile brand">${ic('trophy')}</div><div class="grow muted">Winner gets</div><b class="num brand-text">${money(prize, m.currency)}</b></div>` : ''}
          ${[[m.homeId, m.homeName], [m.awayId, m.awayName]].filter(([id]) => id && id !== uid).map(([id, name]) => html`
            <div class="list-row"><div class="icon-tile">${ic('coins')}</div><div class="grow"><div>Tip ${name}</div><div class="small muted">Free. They get the full amount.</div></div>
            ${tipButton({ to: id, name, context: 'match', refId: m.id })}</div>`)}
          <div class="list-row"><div class="icon-tile">${ic('hash')}</div><div class="grow muted">Match ID</div>
            <button class="row small" data-copy="${m.id}" style="gap:6px">${m.id.slice(-8).toUpperCase()} ${ic('copy')}</button></div>
          ${m.inGameMatchId ? html`<div class="list-row"><div class="icon-tile">${ic('gamepad')}</div><div class="grow muted">In-game match ID</div><span class="small">${m.inGameMatchId}</span></div>` : ''}
          <div class="list-row"><div class="icon-tile">${ic('clock')}</div><div class="grow muted">Created</div><span class="small">${new Date(m.createdAt).toLocaleString()}</span></div>
          ${mine ? html`<a class="list-row" href="/support?category=match&ref=${m.id}" style="color:inherit"><div class="icon-tile">${ic('flag')}</div><div class="grow">Report a problem with this match</div>${ic('chevronRight', 'chev')}</a>` : ''}
        </div>
      </section>
    </div>`);

    bindTipButtons(view);
    bindSponsorButtons(view, () => ({ currency: m.currency, pot: m.sponsorPot, players: `${m.homeName} vs ${m.awayName}` }), () => load());
    if (mine && m.status === 'ready' && m.awayId) mountRoom(view, m, uid, opp);
    if (showChat(m, mine)) {
      mountChat(view, m, uid, mine ? opp : { name: m.awayName, tag: m.awayTag }).then(() => {
        // Opened from a chat notification: jump to the chat.
        if (!scrolled && new URLSearchParams(location.search).has('chat')) { scrolled = true; view.querySelector('#chat')?.scrollIntoView({ behavior: 'smooth', block: 'start' }); }
      });
    }
    view.querySelector('[data-copy]')?.addEventListener('click', (e) => {
      copyText(e.currentTarget.dataset.copy, 'Match ID copied');
    });
    bindActions(uid);
    const ev = view.querySelector('#evidence');
    if (ev) loadEvidence(m.id).then((list) => { ev.innerHTML = String(evidenceGallery(list)); bindEvidence(ev); }).catch((e) => { ev.innerHTML = String(html`<p class="small muted">${e.message}</p>`); });
  }

  function actionArea(m, uid, opp) {
    switch (m.status) {
      case 'ready': return html`${m._captain ? endRequestCard(m, uid, opp) : ''}${uploadArea(m, opp)}${m._captain ? endLink(m) : ''}`;
      case 'submitted':
        if (m.submittedBy === uid || (m.teamSize > 1 && m._submitSide === m._side)) {
          return html`<div class="notice warn">${ic('clock')}<div><b>Waiting for ${opp.name} to check the result</b>
            <div class="small">If they don't dispute, it becomes final in <span class="num" data-countdown="${m.disputeDeadline}">${timeLeft(m.disputeDeadline)}</span> and the money is paid automatically.</div></div></div>`;
        }
        if (!m._captain) return html`<div class="notice warn">${ic('clock')}<div><b>Result uploaded</b><div class="small">Your captain can confirm or dispute it. It becomes final in <span class="num" data-countdown="${m.disputeDeadline}">${timeLeft(m.disputeDeadline)}</span>.</div></div></div>`;
        return html`<div class="card highlight">
          <div class="h2">Is this result correct?</div>
          <p class="muted small" style="margin-top:6px">${opp.name} uploaded the result above. If it's right, confirm it. If it's wrong, dispute it and an admin will check.</p>
          <div class="notice warn" style="margin-top:14px">${ic('clock')}<div class="small">Becomes final automatically in <b class="num" data-countdown="${m.disputeDeadline}">${timeLeft(m.disputeDeadline)}</b></div></div>
          <div class="grid-2" style="margin-top:16px">
            <button class="btn danger" id="dispute">${ic('flag')} Dispute</button>
            <button class="btn primary" id="confirm">${ic('check')} Confirm</button>
          </div></div>`;
      case 'disputed':
        return html`<div class="notice danger">${ic('flag')}<div><b>Result disputed</b><div class="small">An admin is reviewing the screenshot. ${m.disputeReason ? html`Reason: “${m.disputeReason}”. ` : ''}You'll get a notification with the decision.</div></div></div>`;
      case 'review':
        return html`<div class="notice">${ic('shield')}<div><b>Under review</b><div class="small">${m.disputeReason || 'An admin is checking this match.'} You'll be notified of the decision.</div></div></div>`;
      case 'confirmed': {
        const won = m.winnerId === uid;
        const draw = !m.winnerId;
        const bounty = m.escrowKind === 'bounty';
        const prize = m.kind === 'p2p' ? (bounty ? m.stake : Math.floor((m.pool * 80) / 100)) : 0;
        const host = bounty && uid === m.homeId;
        const outcome = bounty
          ? (won && !host ? `${money(prize, m.currency)} bounty was added to your wallet (converted if your wallet is in another currency).`
            : host && (won || draw) ? `Your ${money(prize, m.currency)} bounty is back in your wallet.`
            : host ? `Your challenger took the ${money(prize, m.currency)} bounty.` : 'The bounty went back to the host. Ready for a rematch?')
          : won && prize ? `${money(prize, m.currency)} was added to your wallet.` : draw && m.kind === 'p2p' ? (m.stake > 0 ? 'Both stakes were refunded.' : 'Honours even. Ready for a rematch?') : won ? 'You advance in the tournament.' : 'Better luck next time. Ready for a rematch?';
        return html`<div class="notice ${won ? 'brand' : ''}">${ic(won ? 'trophy' : draw ? 'scale' : 'checkCircle')}<div>
          <b>${won ? 'You won!' : draw ? 'Draw' : 'Match finished'}</b>
          <div class="small">${outcome}</div></div></div>
          ${m.kind === 'p2p' ? html`<a class="btn secondary block" href="/play" style="margin-top:12px">${ic('swords')} Play again</a>` : ''}`;
      }
      case 'void':
        return html`<div class="notice">${ic('xCircle')}<div><b>Match cancelled</b><div class="small">${m.disputeReason || 'No result was submitted in time.'} ${m.escrowKind === 'bounty' ? 'The bounty and hosting fee went back to the host.' : m.stake > 0 ? 'Stakes were refunded.' : ''}</div></div></div>`;
    }
    return '';
  }

  // A pending "end the match" request, for the player who asked or the one who must answer.
  function endRequestCard(m, uid, opp) {
    if (m.kind !== 'p2p' || !m.endRequestedBy) return '';
    const left = html`<b class="num" data-countdown="${m.endDeadline}">${timeLeft(m.endDeadline)}</b>`;
    if (m.endRequestedBy === uid) {
      return html`<div class="notice warn" style="margin-bottom:14px">${ic('clock')}<div class="grow"><b>You asked to end this match</b>
        <div class="small">Waiting for ${opp.name}. If they don't answer in ${left}, the match ends by itself and ${m.escrowKind === 'bounty' ? 'the bounty goes back to the host' : 'stakes are refunded'}.</div>
        <button class="link small" id="end-withdraw" style="margin-top:6px">Take it back, I want to play</button></div></div>`;
    }
    return html`<div class="card highlight" style="margin-bottom:14px">
      <div class="h2">${opp.name} wants to end this match</div>
      ${m.endReason ? html`<p class="small" style="margin-top:6px">“${m.endReason}”</p>` : ''}
      <p class="small muted" style="margin-top:6px">${m.escrowKind === 'bounty' ? 'If it ends, the bounty and fee go back to the host and nobody wins.' : 'If it ends, nobody wins and any stakes are refunded.'} No answer in ${left} and it ends by itself.</p>
      <div class="grid-2" style="margin-top:14px">
        <button class="btn secondary" id="end-decline">${ic('gamepad')} Keep playing</button>
        <button class="btn danger" id="end-agree">${ic('xCircle')} End match</button>
      </div></div>`;
  }

  function endLink(m) {
    if (m.kind !== 'p2p' || m.endRequestedBy) return '';
    return html`<button class="btn ghost block" id="end-match" style="margin-top:12px">${ic('xCircle')} End this match</button>`;
  }

  function endSheet() {
    const friendly = !(m.stake > 0);
    const reasons = ['Accepted by mistake', "Can't play right now", 'Wrong game or settings', 'Opponent not responding'];
    sheet(String(html`${sheetHead('End this match?', friendly ? 'Friendly match: it ends straight away' : 'Your opponent has to agree')}
      <form id="endf">
        <div class="chips" style="flex-wrap:wrap">${reasons.map((r) => html`<button type="button" class="chip" data-reason="${r}">${r}</button>`)}</div>
        <label class="field"><span class="label">Reason <span class="faint">(optional)</span></span>
          <input class="input" name="reason" maxlength="120" placeholder="Tell your opponent why"></label>
        <div class="notice ${friendly ? '' : 'warn'}" style="margin-top:12px">${ic('info')}<div class="small">${friendly
          ? 'Nobody wins or loses. You can both play other matches after.'
          : `${m.escrowKind === 'bounty' ? 'The bounty and hosting fee go back to the host.' : 'Both stakes are refunded.'} If your opponent doesn't answer in 15 minutes, the match ends by itself. Only end matches you haven't played. If you already played, upload the result.`}</div></div>
        <div class="sheet-actions"><button class="btn danger block" type="submit">${friendly ? 'End match' : 'Ask to end match'}</button></div>
      </form>`), {
      label: 'End match',
      onMount(root, close) {
        const f = root.querySelector('#endf');
        root.querySelectorAll('[data-reason]').forEach((b) => b.addEventListener('click', () => {
          root.querySelectorAll('[data-reason]').forEach((x) => x.classList.toggle('active', x === b));
          f.elements.reason.value = b.dataset.reason;
        }));
        f.onsubmit = (e) => {
          e.preventDefault();
          busy(f.querySelector('[type=submit]'), async () => {
            ({ match: m } = await post(`/matches/${m.id}/end`, { reason: f.elements.reason.value }));
            close();
            toast(m.status === 'void' ? 'Match ended' : 'Request sent. Waiting for your opponent.', 'info');
            refreshProfile(); refreshCurrent(); draw();
          });
        };
      },
    });
  }

  function uploadArea(m, opp) {
    const myTag = store.get().profile.gameProfiles.find((g) => g.game === m.game)?.gamertag;
    const g = gameInfo(m.game);
    const football = g.football !== false;
    return html`<div class="card">
      <div class="row between"><div class="h2">Upload the result</div>
        ${m.playDeadline ? html`<span class="badge warn">${ic('clock')}<span class="num" data-countdown="${m.playDeadline}">${timeLeft(m.playDeadline)}</span></span>` : ''}</div>
      <p class="muted small" style="margin-top:6px">${football ? 'After the final whistle' : 'When the match ends'}, take a screenshot of the <b>${resultScreen(m.game)}</b> and upload it here. ${m.teamSize > 1 ? 'Any player in either line-up can upload.' : 'Either player can upload.'}</p>

      ${m.teamSize > 1 ? html`<div class="notice brand" style="margin-top:14px">${ic('users')}<div class="small">The scoreboard must show the players of <b>both teams</b> with their saved names. Any player in your line-up can upload it.</div></div>`
      : html`<div class="notice brand" style="margin-top:14px">${ic('users')}<div class="small">The screenshot must show both names:
        <b>${myTag || 'your name'}</b> and <b>${opp.tag || opp.name}</b></div></div>`}

      <div class="grid-2" style="margin-top:14px">
        <ul class="checklist"><li class="ok">${ic('checkCircle')}<span>${football ? 'Full-time / final result screen' : 'Final scoreboard after the match'}</span></li>
          <li class="ok">${ic('checkCircle')}<span>${g.modeHint || 'Player vs player'}</span></li>
          <li class="ok">${ic('checkCircle')}<span>Whole screen, not cropped</span></li></ul>
        <ul class="checklist"><li class="no">${ic('xCircle')}<span>${football ? 'Scenarios, events or vs AI' : 'Battle royale, bots or training'}</span></li>
          <li class="no">${ic('xCircle')}<span>${football ? 'Pause menu (Resume / Quit)' : 'Screens during a round'}</span></li>
          <li class="no">${ic('xCircle')}<span>Screens without both names</span></li></ul>
      </div>

      <label class="dropzone" style="margin-top:16px" id="drop">
        <input type="file" accept="image/png,image/jpeg,image/webp" id="file" class="sr-only">
        <span id="drop-inner">${ic('upload')}<b>Choose screenshot</b><span class="small faint">PNG or JPG, up to 8 MB</span></span>
      </label>
      <div id="upload-error"></div>
      <button class="btn primary block" id="submit" style="margin-top:14px" disabled>${ic('zap')} Verify & submit result</button>
      <p class="hint center">Our AI reads the score and checks both names. Usually takes 5–15 seconds.</p>
    </div>`;
  }

  // Players chat while the match is on (and read it after); admins can read it.
  function showChat(m, mine) {
    return m.awayId && (mine || can('disputes'));
  }

  function spectatorNote(m) {
    return m.status === 'confirmed' ? '' : html`<div class="notice">${ic('eye')}<div class="small">You're viewing this match. Only the two players can submit or confirm the result.</div></div>`;
  }

  function bindActions() {
    const file = view.querySelector('#file');
    if (file) {
      let chosen = null;
      const submit = view.querySelector('#submit');
      const drop = view.querySelector('#drop');
      const pick = (f) => {
        if (!f) return;
        if (!/^image\/(png|jpeg|webp)$/.test(f.type)) return toast('Please choose a PNG or JPG screenshot', 'err');
        if (f.size > 8 * 1024 * 1024) return toast('That image is larger than 8 MB', 'err');
        chosen = f;
        const url = URL.createObjectURL(f);
        view.querySelector('#drop-inner').innerHTML = `<img src="${url}" alt="Selected screenshot"><span class="small faint">Tap to choose a different image</span>`;
        view.querySelector('#upload-error').innerHTML = '';
        submit.disabled = false;
      };
      file.onchange = () => pick(file.files[0]);
      ['dragover', 'dragenter'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('drag'); }));
      ['dragleave', 'drop'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('drag'); }));
      drop.addEventListener('drop', (e) => pick(e.dataTransfer.files[0]));
      submit.onclick = () => {
        if (!chosen) return;
        submit.innerHTML = String(html`Reading the score…`);
        // Google can be slow when busy; tell the player we are still working.
        const slow = setTimeout(() => { submit.innerHTML = String(html`Still reading… retrying, please wait`); }, 15000);
        busy(submit, async () => {
          try {
            const fd = new FormData();
            fd.append('image', await shrinkScreenshot(chosen), 'result.jpg');
            const res = await upload(`/matches/${m.id}/result`, fd);
            m = res.match;
            toast('Result submitted. Your opponent has 15 minutes to check it.', 'ok', 'Score verified');
            refreshCurrent();
            draw();
          } catch (e) {
            view.querySelector('#upload-error').innerHTML = String(html`<div class="notice danger" style="margin-top:14px">${ic('alert')}<div><b>Screenshot not accepted</b><div class="small">${e.message}</div></div></div>`);
            submit.innerHTML = String(html`${ic('zap')} Try again`);
          } finally {
            clearTimeout(slow);
          }
        });
      };
    }

    view.querySelector('#end-match')?.addEventListener('click', endSheet);
    const respond = (agree) => (e) => busy(e.currentTarget, async () => {
      ({ match: m } = await post(`/matches/${m.id}/end/respond`, { agree }));
      toast(m.status === 'void' ? 'Match ended' : agree ? 'Done' : 'The match is still on', 'info');
      refreshProfile(); refreshCurrent(); draw();
    });
    view.querySelector('#end-agree')?.addEventListener('click', respond(true));
    view.querySelector('#end-decline')?.addEventListener('click', respond(false));
    view.querySelector('#end-withdraw')?.addEventListener('click', respond(false));

    view.querySelector('#confirm')?.addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      const ok = await confirmSheet({ title: 'Confirm this result?', message: 'This makes the result final straight away and settles the match. You can’t undo it.', confirm: 'Yes, it’s correct' });
      if (!ok) return;
      busy(btn, async () => {
        ({ match: m } = await post(`/matches/${m.id}/confirm`));
        toast('Result confirmed');
        refreshProfile(); refreshCurrent(); draw();
      });
    });

    view.querySelector('#dispute')?.addEventListener('click', () => {
      sheet(String(html`${sheetHead('Dispute result', 'An admin will check both sides')}
        <form id="dsp"><label class="field"><span class="label">What's wrong?</span>
          <textarea class="textarea" name="reason" maxlength="500" required placeholder="e.g. The real score was 2–3. The screenshot is from a different match."></textarea></label>
          <label class="field"><span class="label">Your screenshot as proof <span class="faint">(recommended)</span></span>
            <input class="input" type="file" name="image" accept="image/png,image/jpeg,image/webp" style="padding-top:12px"></label>
          <div class="notice warn" style="margin-top:12px">${ic('alert')}<div class="small">False disputes slow everyone down and may lead to account restrictions.</div></div>
          <div class="sheet-actions"><button class="btn danger block" type="submit">Send dispute</button></div></form>`), {
        label: 'Dispute',
        onMount(root, close) {
          root.querySelector('#dsp').onsubmit = (e) => {
            e.preventDefault();
            busy(e.target.querySelector('[type=submit]'), async () => {
              const form = new FormData(e.target);
              const fd = new FormData();
              fd.append('reason', form.get('reason'));
              const proof = form.get('image');
              if (proof && proof.size) fd.append('image', await shrinkScreenshot(proof), 'proof.jpg');
              ({ match: m } = await upload(`/matches/${m.id}/dispute`, fd));
              close();
              toast('Dispute sent. An admin will review it.', 'info');
              refreshCurrent(); draw();
            });
          };
        },
      });
    });
  }

  const onUpdate = (e) => { if (e.detail.id === id) { m = e.detail; if (!view.querySelector('#file')?.files?.length) draw(); } };
  const onRoom = (e) => { if (e.detail?.matchId === id && m) { const uid = store.get().profile.id; mountRoom(view, m, uid, uid === m.homeId ? { name: m.awayName, tag: m.awayTag } : { name: m.homeName, tag: m.homeTag }); } };
  // Back in the app: reload the match in case it changed while away.
  const onResume = () => { if (m && !view.querySelector('#file')?.files?.length && !document.querySelector('.sheet')) load(); };
  document.addEventListener('app_resume', onResume);
  document.addEventListener('match_update', onUpdate);
  document.addEventListener('match_room', onRoom);
  rt.joinRoom('match:' + id); // live updates for this match only
  await load();
  return () => { document.removeEventListener('app_resume', onResume); document.removeEventListener('match_update', onUpdate); document.removeEventListener('match_room', onRoom); rt.leaveRoom('match:' + id); };
}

// Phone screenshots are often 2–5 MB PNGs. Re-encode large ones as a JPEG
// no wider than 1920px: still sharp enough to read names and scores, but much
// faster to upload on mobile data and quicker for the AI to process.
export async function shrinkScreenshot(file) {
  const MAX = 1920;
  if (file.size < 1024 * 1024 && file.type === 'image/jpeg') return file;
  const bitmap = await createImageBitmap(file).catch(() => null);
  if (!bitmap) return file;
  const scale = Math.min(1, MAX / Math.max(bitmap.width, bitmap.height));
  if (scale === 1 && file.size < 1024 * 1024) { bitmap.close?.(); return file; }
  const canvas = Object.assign(document.createElement('canvas'), {
    width: Math.round(bitmap.width * scale), height: Math.round(bitmap.height * scale),
  });
  canvas.getContext('2d').drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close?.();
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.9));
  return blob && blob.size < file.size ? blob : file;
}
