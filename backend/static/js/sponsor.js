// Co-sponsored bounties: people who aren't playing add money to a bounty's
// prize. The winner gets it; a draw returns it (fee kept); an unplayed match
// returns everything.
import { post } from './api.js';
import { store } from './store.js';
import { html, ic, money, sym, sheet, sheetHead, busy, toast } from './ui.js';
import { refreshProfile } from './app.js';
import { navigate } from './router.js';

const MIN = { NGN: 200, GHS: 2 }; // major units, same as the server

// sponsorButton: shown to people who aren't playing in the bounty.
export const sponsorButton = (challengeId, label = 'Sponsor') =>
  html`<button class="btn secondary sm" data-sponsor="${challengeId}">${ic('plus')} ${label}</button>`;

// sponsorSheet asks how much to add and sends it.
export function sponsorSheet({ challengeId, currency, pot = 0, players = '', onDone }) {
  const profile = store.get().profile || {};
  const cur = currency || profile.currency || 'NGN';
  const feePct = store.get().hostFeePercent || 20;
  if (profile.currency && profile.currency !== cur) {
    return toast(`This bounty is in ${cur}. Only players with a ${sym(cur)} wallet can sponsor it.`, 'info');
  }
  const start = MIN[cur] * 5;
  sheet(String(html`${sheetHead('Add to the prize', players ? `Sponsor ${players}` : 'Sponsor this bounty')}
    <form id="spf">
      <div class="field"><span class="label">Amount for the winner</span>
        <div class="input-money"><span class="cur">${sym(cur)}</span><input class="input num" name="amount" inputmode="numeric" pattern="[0-9]*" value="${start}" aria-label="Sponsor amount"></div>
        <span class="hint">At least ${money(MIN[cur] * 100, cur)}.${pot ? html` Sponsors have added ${money(pot, cur)} so far.` : ''}</span></div>
      <div class="card flat" style="margin-top:14px" id="sps"></div>
      <ul class="checklist" style="margin-top:14px">
        <li class="ok">${ic('check')}<span>The <b>winner of the match</b> gets your money, whoever it is.</span></li>
        <li class="ok">${ic('check')}<span>A draw: your money comes back (the ${feePct}% fee is kept).</span></li>
        <li class="ok">${ic('check')}<span>Not played, cancelled or expired: everything comes back.</span></li>
        <li class="ok">${ic('check')}<span>You can't play in a match you sponsor. Sponsoring is a gift: you never win money back.</span></li>
      </ul>
      <button class="btn primary block" type="submit" style="margin-top:16px" id="spgo">Sponsor</button>
    </form>`), {
    label: 'Sponsor a bounty',
    onMount(root, close) {
      const f = root.querySelector('#spf');
      const sum = root.querySelector('#sps');
      const calc = () => {
        const a = Math.max(0, Math.floor(+f.amount.value || 0)) * 100;
        const fee = Math.ceil(a * feePct / 100);
        sum.innerHTML = String(html`
          <div class="row between small"><span class="muted">For the winner</span><b class="num">${money(a, cur)}</b></div>
          <div class="row between small" style="margin-top:6px"><span class="muted">Sponsor fee (${feePct}%)</span><b class="num">${money(fee, cur)}</b></div>
          <div class="divider" style="margin:10px 0"></div>
          <div class="row between"><span>Taken from your wallet</span><b class="h3 num">${money(a + fee, cur)}</b></div>`);
        root.querySelector('#spgo').textContent = `Sponsor · ${money(a + fee, cur)}`;
        return { a, fee };
      };
      f.amount.oninput = calc;
      calc();
      f.onsubmit = (e) => {
        e.preventDefault();
        const { a, fee } = calc();
        if (a < MIN[cur] * 100) return toast(`The smallest amount is ${money(MIN[cur] * 100, cur)}`, 'err');
        if ((store.get().profile?.balance ?? 0) < a + fee) {
          toast(`You need ${money(a + fee, cur)} in your wallet. Top up first.`, 'info');
          close();
          return navigate('/wallet?deposit=' + Math.ceil((a + fee - (store.get().profile?.balance || 0)) / 100));
        }
        busy(root.querySelector('#spgo'), async () => {
          const { sponsor } = await post('/lobby/sponsor', { challengeId, amount: a });
          close();
          toast(`Thanks! The winner now also gets ${money(sponsor.pot, sponsor.currency)} from sponsors.`, 'ok');
          refreshProfile();
          onDone?.();
        });
      };
    },
  });
}

// bindSponsorButtons wires every [data-sponsor] button inside root.
export function bindSponsorButtons(root, find, onDone) {
  root.querySelectorAll('[data-sponsor]').forEach((b) => (b.onclick = () => sponsorSheet({ ...find(b.dataset.sponsor), challengeId: b.dataset.sponsor, onDone })));
}
