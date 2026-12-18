import { get, post, del, upload, api } from '../api.js';
import { store, gameName, can } from '../store.js';
import { html, ic, avatar, money, timeAgo, empty, skeleton, sheet, sheetHead, busy, toast, confirmSheet, statusBadge, scoreLine, copyText, focusOn } from '../ui.js';
import { sk } from '../skeletons.js';
import { gameChips, loadEvidence, evidenceGallery, bindEvidence } from '../components.js';
import { adminSponsors } from '../sponsors.js';
import { gameInfo } from '../store.js';
import { cupFormats, ffaSizes } from '../gamebrand.js';
import { settingsPicker, bindSettingsPicker, hasSettings } from '../roomsettings.js';

// Each tab needs one admin power ('' = any admin). "admins" is the owner only.
const TABS = [['overview', 'Overview', ''], ['online', 'Online', 'users'], ['review', 'Review', 'disputes'], ['withdrawals', 'Withdrawals', 'withdrawals'], ['tournaments', 'Tournaments', 'cups'],
  ['sponsors', 'Sponsors', 'cups'], ['support', 'Support', 'support'], ['money', 'Money', 'money'], ['users', 'Users', 'users'], ['clips', 'Clips', 'clips'], ['ocr', 'OCR test', 'disputes'], ['switches', 'Switches', 'admins'], ['admins', 'Admins', 'admins']];

export default async function admin(view, { query }) {
  if (!store.get().profile?.isAdmin) {
    view.innerHTML = String(html`<div class="page">${empty('lock', 'Admins only', 'You do not have access to this page.')}</div>`);
    return;
  }
  const tabs = TABS.filter(([, , perm]) => !perm || can(perm));
  let tab = tabs.some(([k]) => k === query.tab) ? query.tab : 'overview';
  // Alerts open the exact thing: /admin?tab=clips&status=pending&item=<clip id>.
  let jump = query.item || '';
  if (query.status) {
    if (tab === 'withdrawals' && WD_TABS.some(([k]) => k === query.status)) wdStatus = query.status;
    if (tab === 'clips' && ['pending', 'approved'].includes(query.status)) clipStatus = query.status;
    if (tab === 'support' && ['open', 'answered', 'closed'].includes(query.status)) supportStatus = query.status;
  }
  view.innerHTML = String(html`<div class="page">
    <div class="h1">Admin</div>
    ${can('admins') ? '' : html`<p class="small muted row" style="margin-top:4px;gap:6px;align-items:flex-start">${ic('shield')}<span>Your access: ${tabs.slice(1).map(([, l]) => l).join(', ')}. Ask the owner for more.</span></p>`}
    <button class="notice brand" id="admin-alerts" type="button" style="margin-top:12px;width:100%;text-align:left;color:inherit">${ic('bellRing')}<div class="grow small"><b>Never miss an admin alert.</b> Admin alerts buzz longest and stay on screen until you tap them. Set up your phone once and send a test.</div>${ic('chevronRight')}</button>
    <div class="chips" style="margin-top:14px" role="tablist">${tabs.map(([k, l]) => html`<button class="chip" data-tab="${k}" role="tab">${l}</button>`)}</div>
    <div id="body" style="margin-top:16px"></div></div>`);
  const body = view.querySelector('#body');
  view.querySelector('#admin-alerts').onclick = async () => (await import('../phoneguide.js')).phoneGuide();
  view.querySelectorAll('[data-tab]').forEach((b) => (b.onclick = () => { tab = b.dataset.tab; draw(); }));

  async function draw() {
    view.querySelectorAll('[data-tab]').forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
    body.innerHTML = String(sk.adminRows());
    try { await ({ overview, review, withdrawals, tournaments, sponsors: adminSponsors, support, money: moneyTab, users, ocr, admins: adminsTab, online: onlineTab, switches: switchesTab, clips: clipsTab })[tab](body, draw); }
    catch (e) { body.innerHTML = String(empty('alert', 'Could not load', e.message)); }
    if (jump) {
      const el = body.querySelector(`[data-item="${CSS.escape(jump)}"]`) || body.querySelector('#' + CSS.escape(jump));
      jump = '';
      if (el) focusOn(el);
      else toast('That one is no longer in this list. It may already have been handled.', 'info');
    }
    view.querySelector(`[data-tab="${tab}"]`)?.scrollIntoView({ block: 'nearest', inline: 'center' });
  }
  await draw();
}

async function overview(body) {
  const { stats: s } = await get('/admin/stats');
  // Naira and cedis side by side (never added together).
  const both = (v) => (v && typeof v === 'object' ? `${money(v.NGN || 0, 'NGN')} · ${money(v.GHS || 0, 'GHS')}` : money(v));
  body.innerHTML = String(html`<div class="grid-2">
    <a class="stat" href="${can('users') ? '/admin?tab=users' : '#'}" style="color:inherit"><div class="v num">${s.users}</div><div class="k">Players</div></a>
    <div class="stat"><div class="v num">${s.activeMatches}</div><div class="k">Active matches</div></div>
    <a class="stat" href="${can('disputes') ? '/admin?tab=review' : '#'}" style="color:inherit"><div class="v num ${s.needsReview ? 'danger-text' : ''}">${s.needsReview}</div><div class="k">Need review</div></a>
    <a class="stat" href="${can('withdrawals') ? '/admin?tab=withdrawals&status=pending' : '#'}" style="color:inherit"><div class="v num ${s.pendingWithdrawals ? 'danger-text' : ''}">${s.pendingWithdrawals}</div><div class="k">Withdrawals pending</div></a>
    ${s.walletTotal != null ? html`<div class="stat"><div class="v num">${both(s.walletTotal)}</div><div class="k">Wallet balances</div></div>
    <div class="stat"><div class="v num">${both(s.inEscrow)}</div><div class="k">In escrow</div></div>
    <div class="stat"><div class="v num brand-text">${both(s.feesToday)}</div><div class="k">Income, 24h</div></div>` : ''}
  </div>`);
}

async function review(body, redraw) {
  const { matches } = await get('/admin/matches/review');
  if (!matches.length) { body.innerHTML = String(html`<div class="card flat">${empty('shield', 'Nothing to review', 'Disputed and overdue matches appear here.')}</div>`); return; }
  body.innerHTML = String(html`<div class="stack">${matches.map((m) => html`<div class="card" data-item="${m.id}">
    <div class="row between"><span class="eyebrow">${m.kind === 'p2p' ? '1v1 · ' + money(m.stake, m.currency) : m.tournamentName + ' · R' + m.round} · ${gameName(m.game)}</span>${statusBadge(m.status)}</div>
    <div class="versus" style="margin:14px 0">
      <div class="side"><div class="name">${m.homeName}</div><div class="tag">${m.homeTag}</div></div>
      <div class="mid">${scoreLine(m)}</div>
      <div class="side"><div class="name">${m.awayName}</div><div class="tag">${m.awayTag}</div></div></div>
    ${m.disputeReason ? html`<div class="notice warn">${ic('flag')}<div class="small"><b>${m.status === 'disputed' ? 'Dispute' : 'Reason'}:</b> ${m.disputeReason}</div></div>` : ''}
    <div class="small faint" style="margin-top:8px">Created ${timeAgo(m.createdAt)} · ID ${m.id}</div>
    <div class="grid-3" style="margin-top:12px">
      <button class="btn secondary sm" data-ocr="${m.id}">${ic('image')} Evidence</button>
      <button class="btn danger sm" data-void="${m.id}">${ic('xCircle')} Void</button>
      <button class="btn primary sm" data-resolve="${m.id}">${ic('check')} Decide</button></div>
  </div>`)}</div>`);

  body.querySelectorAll('[data-ocr]').forEach((b) => (b.onclick = () => busy(b, async () => {
    const [{ ocr }, shots] = await Promise.all([get(`/admin/matches/${b.dataset.ocr}/ocr`), loadEvidence(b.dataset.ocr)]);
    sheet(String(html`${sheetHead('Evidence')}${evidenceGallery(shots)}
      <div class="h3" style="margin-top:18px">What the AI read</div>
      <pre style="white-space:pre-wrap;font-size:13px;color:var(--text-2)">${ocr ? JSON.stringify(ocr, null, 2) : 'No AI reading for this match.'}</pre>`),
    { label: 'Evidence', onMount: (root) => bindEvidence(root) });
  })));
  body.querySelectorAll('[data-void]').forEach((b) => (b.onclick = async () => {
    const m = matches.find((x) => x.id === b.dataset.void);
    const ok = await confirmSheet({ title: 'Void match?', message: m.kind === 'p2p' ? 'Both stakes are refunded and the match is cancelled.' : 'The result is cleared so the players replay the match.', confirm: 'Void match', danger: true });
    if (ok) busy(b, async () => { await post(`/admin/matches/${m.id}/void`, { reason: 'Voided by admin.' }); toast('Match voided'); redraw(); });
  }));
  body.querySelectorAll('[data-resolve]').forEach((b) => (b.onclick = () => {
    const m = matches.find((x) => x.id === b.dataset.resolve);
    sheet(String(html`${sheetHead('Decide final score', m.homeName + ' vs ' + m.awayName)}
      <form id="rs"><div class="grid-2">
        <label class="field"><span class="label">${m.homeName} (home)</span><input class="input num" name="h" inputmode="numeric" required value="${m.scoreHome ?? ''}"></label>
        <label class="field" style="margin-top:0"><span class="label">${m.awayName} (away)</span><input class="input num" name="a" inputmode="numeric" required value="${m.scoreAway ?? ''}"></label></div>
        <div class="grid-2" style="margin-top:12px">
        <label class="field"><span class="label">Pens home (if any)</span><input class="input num" name="ph" inputmode="numeric" value="${m.pensHome ?? ''}"></label>
        <label class="field" style="margin-top:0"><span class="label">Pens away</span><input class="input num" name="pa" inputmode="numeric" value="${m.pensAway ?? ''}"></label></div>
        <div class="notice warn" style="margin-top:14px">${ic('alert')}<div class="small">This is final and pays out immediately.</div></div>
        <div class="sheet-actions"><button class="btn primary block" type="submit">Confirm & settle</button></div></form>`), {
      onMount(root, close) {
        root.querySelector('#rs').onsubmit = (e) => {
          e.preventDefault();
          const f = new FormData(e.target);
          const n = (k) => (f.get(k) === '' ? null : parseInt(f.get(k), 10));
          busy(e.target.querySelector('[type=submit]'), async () => {
            await post(`/admin/matches/${m.id}/resolve`, { scoreHome: n('h'), scoreAway: n('a'), pensHome: n('ph'), pensAway: n('pa') });
            close(); toast('Match settled'); redraw();
          });
        };
      },
    });
  }));
}

let wdStatus = 'pending';
const WD_TABS = [['pending', 'Waiting'], ['processing', 'Sending'], ['paid', 'Paid'], ['reversed', 'Returned'], ['failed', 'Failed']];

// The server's address for Flutterwave's IP whitelist: which one it uses now,
// and which past addresses worked (✓) or were refused (✗).
function serverIPCard(d) {
  if (!d) return '';
  const cur = d.ips.find((x) => x.current) || { ip: d.current, ok: 0, refused: 0, added: false, versions: [] };
  const known = cur.ok > 0 || cur.added;
  const state = (x) => (x.refused > 0 && !x.ok && !x.added ? html`<span class="badge danger">✗ Refused</span>` : x.ok > 0 ? html`<span class="badge brand">✓ Worked</span>` : x.added ? html`<span class="badge brand">Added</span>` : html`<span class="badge warn">Not added?</span>`);
  return html`<div class="card ${known ? 'flat' : 'highlight'}" id="srv-ip" style="margin-bottom:14px">
    <div class="row between" style="gap:8px"><div class="h3">${ic('shield')} Server address for Flutterwave</div>${d.current ? state(cur) : ''}</div>
    ${d.current ? html`<div class="row" style="gap:10px;margin-top:10px">
        <code class="h2 num grow" style="font-size:20px">${d.current}</code>
        <button class="btn secondary sm" data-copy-ip="${d.current}">${ic('copy')} Copy</button></div>
      ${d.relay ? html`<p class="small" style="margin-top:6px">${ic('shield')} <b>Fixed address.</b> Every Flutterwave call goes through your relay server, so this address never changes. Add it once in Flutterwave → Settings → IP Whitelisting.</p>` : ''}
      <p class="small muted" style="margin-top:6px">${known ? 'Transfers from this address are allowed.' : html`<b>Add this address</b> in Flutterwave → Settings → IP Whitelisting, otherwise transfers fail with 403.`}</p>
      ${!cur.added ? html`<button class="btn ${known ? 'ghost' : 'primary'} sm" style="margin-top:8px" data-added-ip="${d.current}">${ic('check')} I've added it</button>` : ''}`
      : html`<p class="small muted" style="margin-top:6px">Couldn't look up the address right now. Try again in a minute.</p>`}
    ${d.ips.length > 1 || (d.ips.length && !d.ips[0].current) ? html`<details style="margin-top:12px"><summary class="small">${ic('chevronDown')} Addresses used before (${d.ips.length})</summary>
      <div class="list" style="margin-top:8px">${d.ips.map((x) => html`<div class="list-row" style="gap:8px">
        <div class="grow" style="min-width:0"><div class="small"><b class="num">${x.ip}</b>${x.current ? ' · now' : ''}</div>
          <div class="tiny faint">Last used ${timeAgo(x.lastSeen)} · ${x.versions.length} update${x.versions.length === 1 ? '' : 's'} · ${x.ok} sent · ${x.refused} refused</div></div>
        ${state(x)}<button class="btn ghost sm" data-copy-ip="${x.ip}" aria-label="Copy ${x.ip}">${ic('copy')}</button></div>`)}</div>
      <p class="tiny faint" style="margin-top:8px">${d.relay ? 'Older addresses are from before the relay server; you can remove them from Flutterwave.' : 'Render sends from a shared pool of 512 changing addresses, so Flutterwave can keep refusing it. The fix is a relay server with one fixed address (FLUTTERWAVE_PROXY_URL).'}</p></details>` : ''}
  </div>`;
}

// Are payout results reaching us? Each provider's webhook, plus the server's own checks.
const WEBHOOK_HELP = {
  flutterwave: 'Flutterwave → Settings → Webhooks: URL <code style="word-break:break-all">https://crestarena.com/api/payments/flutterwave/webhook</code>, Secret hash = the same text as FLUTTERWAVE_WEBHOOK_HASH in Render, and tick the transfer and charge events.',
  paystack: 'Paystack → Settings → API Keys & Webhooks: Live Webhook URL <code style="word-break:break-all">https://crestarena.com/api/payments/webhook</code>.',
};
function payoutHealthCard(d) {
  if (!d) return '';
  const { health: h } = d;
  const providers = [['flutterwave', 'Flutterwave', d.flutterwave], ['paystack', 'Paystack', d.paystack]].filter((x) => x[2]);
  if (!providers.length) return '';
  const rows = providers.map(([key, name]) => {
    const w = h.webhooks.find((x) => x.provider === key);
    return html`<div class="list-row" style="gap:8px;align-items:flex-start">
      <div class="grow" style="min-width:0"><div class="small"><b>${name}</b></div>
        ${w ? html`<div class="tiny faint">Last message ${timeAgo(w.lastAt)} (${w.lastEvent}) · ${w.count} received</div>`
          : html`<div class="tiny faint">No message received yet. To get results instantly: ${html([WEBHOOK_HELP[key]])}</div>`}</div>
      ${w ? html`<span class="badge brand">✓ Connected</span>` : html`<span class="badge warn">Not set up?</span>`}</div>`;
  });
  return html`<div class="card flat" style="margin-bottom:14px">
    <div class="row between" style="gap:8px"><div class="h3 row" style="gap:8px">${ic('check')}<span>Payment confirmations</span></div>
      ${h.sending ? html`<span class="badge warn">${h.sending} sending</span>` : html`<span class="badge brand">All settled</span>`}</div>
    <div class="list" style="margin-top:8px">${rows}</div>
    <p class="tiny faint" style="margin-top:8px">The server also asks the provider itself every few minutes about every payout still sending, so each one ends as <b>Paid ✓</b> or <b>Failed</b> (money back to the player) even if a message is lost.${h.oldest ? ' Oldest still sending: ' + timeAgo(h.oldest) + '.' : ''}</p></div>`;
}

// Test payments: a Paystack TEST key lets anyone "pay" with a test number.
// The server now refuses those; this finds the ones credited before, and
// takes them back out of the wallets.
function testPayCard() {
  if (!can('money')) return '';
  return html`<div class="card flat" id="tp-card" style="margin-bottom:14px">
    <div class="h3 row" style="gap:8px">${ic('alert')}<span>Test payments</span></div>
    <p class="tiny faint" style="margin-top:6px">Finds wallets that were credited by Paystack TEST payments (not real money) and lets you take that money back. It checks every Paystack top-up of the last 90 days, so it takes a minute.</p>
    <div id="tp-out"></div>
    <button class="btn secondary block" id="tp-find" style="margin-top:10px">Find test payments</button></div>`;
}
function bindTestPay(body) {
  const card = body.querySelector('#tp-card');
  if (!card) return;
  const out = card.querySelector('#tp-out');
  const find = async () => {
    const { deposits: list, testKeys } = await get('/admin/test-payments');
    const warn = testKeys?.length ? html`<div class="notice danger" style="margin-top:8px">${ic('alert')}<div class="small">The Paystack key for <b>${testKeys.join(' and ')}</b> in Render is a <b>TEST</b> key. Players can't pay with it now. Put the <b>LIVE</b> secret and public keys in Render${testKeys.includes('GHS') ? ' (PAYSTACK_SECRET_KEY_GH, PAYSTACK_PUBLIC_KEY_GH)' : ''} after removing the test payments below.</div></div>` : '';
    if (!list.length) { out.innerHTML = String(html`${warn}<div class="notice brand" style="margin-top:8px"><div class="small">✓ No test payments in any wallet.</div></div>`); return; }
    out.innerHTML = String(html`${warn}<div class="list" style="margin-top:8px">${list.map((d) => html`<label class="list-row" style="gap:10px;align-items:flex-start">
        <input type="checkbox" data-tp="${d.reference}" checked style="margin-top:4px">
        <div class="grow" style="min-width:0"><a class="small" href="/admin/users/${d.userId}"><b>${d.username || 'Player'}</b></a>
          <div class="tiny faint" style="word-break:break-all">${timeAgo(d.paidAt)} · ${d.reason === 'test' ? 'Paystack TEST payment' : 'not found on live Paystack'} · ${d.reference}</div>
          ${d.balance < d.amount ? html`<div class="tiny danger-text">Wallet has only ${money(d.balance, d.currency)}: the rest was already used.</div>` : ''}</div>
        <b class="num danger-text">${money(d.amount, d.currency)}</b></label>`)}</div>
      <button class="btn danger block" id="tp-undo" style="margin-top:10px">Remove ticked payments from wallets</button>`);
    out.querySelector('#tp-undo').onclick = async (e) => {
      const refs = [...out.querySelectorAll('[data-tp]:checked')].map((x) => x.dataset.tp);
      if (!refs.length) return toast('Tick at least one payment', 'info');
      if (!(await confirmSheet({ title: `Remove ${refs.length} test payment${refs.length === 1 ? '' : 's'}?`, message: 'Each one is checked with Paystack again first. The money comes out of the wallets and the players are told why. Real payments are never touched.', confirm: 'Remove', danger: true }))) return;
      busy(e.currentTarget, async () => {
        const { results } = await post('/admin/test-payments/undo', { references: refs });
        const ok = results.filter((r) => !r.error), short = ok.filter((r) => r.short > 0);
        toast(`Removed ${ok.length} of ${results.length}.${short.length ? ` ${short.length} player${short.length === 1 ? ' had' : 's had'} already used some of it: check them.` : ''}`, short.length || ok.length < results.length ? 'info' : undefined);
        await find();
      });
    };
  };
  card.querySelector('#tp-find').onclick = (e) => busy(e.currentTarget, async () => { await find(); e.target.closest('button').textContent = 'Check again'; });
}

// What the provider says about one payout.
function payoutStatus(w) {
  const who = w.provider === 'paystack' ? 'Paystack' : 'Flutterwave';
  if (w.status === 'paid') {
    if (w.confirmedVia === 'admin') return html`<div class="notice"><div class="small">✓ Marked paid by an admin ${w.confirmedAt ? timeAgo(w.confirmedAt) : ''}</div></div>`;
    if (w.confirmedAt) return html`<div class="notice brand"><div class="small">✓ <b>Money arrived.</b> Confirmed by ${who} ${timeAgo(w.confirmedAt)}${w.confirmedVia === 'check' ? ' (server check)' : ''}.</div></div>`;
    return html`<div class="tiny faint" style="margin-top:6px">Paid before confirmations were tracked. Tap Check now to ask ${who}.</div>`;
  }
  if (w.status === 'processing') return html`<div class="notice warn"><div class="small"><b>Sending.</b> ${w.providerStatus ? html`${who} says <b>${w.providerStatus}</b>${w.providerMessage ? ': ' + w.providerMessage : ''}.` : html`Waiting for ${who}'s answer.`}
    ${w.checkedAt ? html` Checked ${timeAgo(w.checkedAt)}.` : ''} Started ${timeAgo(w.updatedAt)}.</div></div>`;
  if (w.status === 'failed' || w.status === 'reversed') return html`<div class="notice danger"><div class="small">✗ ${w.status === 'reversed' ? 'Sent back by the bank' : 'Failed'}${w.providerMessage ? ': ' + w.providerMessage : ''}. The money went back to the player's wallet.</div></div>`;
  return '';
}

async function withdrawals(body, redraw) {
  const [{ withdrawals: list }, bal, ips, health] = await Promise.all([get('/admin/withdrawals?status=' + wdStatus), can('money') ? get('/admin/payout-balances').catch(() => null) : null,
    get('/admin/server-ips').catch(() => null), get('/admin/payout-health').catch(() => null)]);
  const seg = html`${serverIPCard(ips)}${testPayCard()}${payoutHealthCard(health)}<div class="chips" style="margin-bottom:12px">${WD_TABS.map(([k, l]) => html`<button class="chip ${k === wdStatus ? 'active' : ''}" data-wds="${k}">${l}</button>`)}</div>`;
  const bindSeg = () => {
    bindTestPay(body);
    body.querySelectorAll('[data-wds]').forEach((b) => (b.onclick = () => { wdStatus = b.dataset.wds; redraw(); }));
    body.querySelectorAll('[data-copy-ip]').forEach((b) => (b.onclick = () => copyText(b.dataset.copyIp, 'Copied ' + b.dataset.copyIp)));
    body.querySelectorAll('[data-added-ip]').forEach((b) => (b.onclick = () => busy(b, async () => {
      await post(`/admin/server-ips/${encodeURIComponent(b.dataset.addedIp)}/added`, { added: true });
      toast('Saved. Transfers from ' + b.dataset.addedIp + ' should now go through.'); redraw();
    })));
    // Ask the provider right now.
    body.querySelectorAll('[data-check]').forEach((b) => (b.onclick = () => busy(b, async () => {
      const { check: r } = await post(`/admin/withdrawals/${b.dataset.check}/check`);
      if (r.status === 'paid') toast(r.confirmedVia === 'admin' ? 'Marked paid by an admin.' : '✓ Confirmed: the money arrived.');
      else if (r.status === 'failed' || r.status === 'reversed') toast('Failed' + (r.providerMessage ? ': ' + r.providerMessage : '') + '. The money went back to the player.', 'info');
      else toast('Still sending. The provider says ' + (r.providerStatus || 'nothing yet') + '.', 'info');
      redraw();
    })));
  };
  const balances = bal ? html`<div class="card" style="margin-bottom:12px"><div class="h3">Provider balances (transfers are paid from these)</div>
    <div class="list" style="margin-top:8px">${[['Paystack', bal.paystack], ['Flutterwave', bal.flutterwave]].flatMap(([name, m]) => Object.entries(m || {}).map(([cur, b]) => [name + ' ' + cur, cur, b])).map(([label, cur, b]) => html`<div class="list-row"><div class="grow muted">${label}${b.error ? html` <span class="tiny danger-text">${b.error}</span>` : ''}</div>
      <b class="num ${b.balance != null && b.balance < (bal.waiting?.[cur] || 0) ? 'danger-text' : ''}">${b.balance != null ? money(b.balance, cur) : '—'}</b><span class="tiny faint" style="margin-left:8px">waiting ${money(bal.waiting?.[cur] || 0, cur)}</span></div>`)}</div>
    <p class="tiny faint" style="margin-top:8px">Automatic payouts: ${['NGN', 'GHS'].map((c) => `${c} up to ${bal.autoPayoutLimit?.[c] ? money(bal.autoPayoutLimit[c], c) : 'off'}`).join(' · ')} (AUTO_PAYOUT_LIMIT_NGN / _GHS in Render). The balance goes down when payouts leave and up when deposits arrive. If it is below "waiting", top up on the provider dashboard.</p></div>` : '';
  if (wdStatus !== 'pending') {
    body.innerHTML = String(html`${seg}${balances}${list.length ? html`<div class="stack">${list.map((w) => html`<div class="card" data-item="${w.id}">
      <div class="row between"><div class="h2 num">${money(w.payout ?? w.amount, w.currency)}</div><span class="small faint">${timeAgo(w.createdAt)}</span></div>
      <div class="small" style="margin-top:8px"><b>${w.accountName}</b> · ${w.bankName} · ${w.accountNumber}</div>
      <div class="small muted">${w.username} (${w.email})</div>
      ${w.note ? html`<div class="tiny faint" style="margin-top:6px">${w.note}</div>` : ''}
      <div style="margin-top:10px">${payoutStatus(w)}</div>
      ${(wdStatus === 'processing' || wdStatus === 'paid') && w.confirmedVia !== 'admin' && w.provider ? html`<button class="btn secondary sm block" style="margin-top:10px" data-check="${w.id}">${ic('refresh')} Check now with ${w.provider === 'paystack' ? 'Paystack' : 'Flutterwave'}</button>` : ''}
      ${wdStatus === 'processing' || wdStatus === 'paid' ? html`<div class="grid-2" style="margin-top:12px">
        ${wdStatus === 'processing' ? html`<button class="btn secondary sm" data-manual="${w.id}">Mark paid</button>` : html`<span></span>`}
        ${can('money') ? html`<button class="btn danger sm" data-refund="${w.id}">Refund to wallet</button>` : html`<span></span>`}</div>` : ''}
    </div>`)}</div>` : html`<div class="card flat">${empty('bank', 'Nothing here', 'Withdrawals with this status appear here.')}</div>`}`);
    bindSeg();
    bindManual(body, list, redraw);
    body.querySelectorAll('[data-refund]').forEach((b) => (b.onclick = () => {
      const w = list.find((x) => x.id === b.dataset.refund);
      sheet(String(html`${sheetHead('Refund to wallet', money(w.amount, w.currency) + ' back to ' + w.username)}
        <div class="notice warn">${ic('alert')}<div class="small">${wdStatus === 'paid'
          ? html`Only if the money <b>did not arrive</b>: check that the Paystack or Flutterwave dashboard shows this transfer as <b>reversed</b> or failed. Refunding a payout that arrived pays the player twice.`
          : html`Use this when a transfer is stuck or was blocked (e.g. "IP address not whitelisted"). Check the provider dashboard first: if it went through, use "Mark paid" instead.`}</div></div>
        <form id="rf" style="margin-top:14px"><label class="field"><span class="label">Reason shown to the player</span>
          <input class="input" name="reason" required minlength="3" value="${wdStatus === 'paid' ? 'Your bank sent the transfer back. The money is back in your wallet.' : 'The transfer could not be completed. The money is back in your wallet.'}"></label>
          <div class="sheet-actions"><button class="btn danger block">Refund ${money(w.amount, w.currency)}</button></div></form>`), {
        label: 'Refund withdrawal',
        onMount(root, close) {
          root.querySelector('#rf').onsubmit = (e) => {
            e.preventDefault();
            busy(e.target.querySelector('button'), async () => {
              await post(`/admin/withdrawals/${w.id}/refund`, { reason: new FormData(e.target).get('reason') });
              close(); toast('Refunded. The player has been notified.'); redraw();
            });
          };
        },
      });
    }));
    return;
  }

  if (!list.length) { body.innerHTML = String(html`${seg}${balances}<div class="card flat">${empty('bank', 'No pending withdrawals', 'New requests appear here for approval.')}</div>`); bindSeg(); return; }
  body.innerHTML = String(html`${seg}${balances}<div class="stack">${list.map((w) => html`<div class="card" data-item="${w.id}">
    <div class="row between"><div><div class="h2 num">${money(w.payout ?? w.amount, w.currency)}</div>${w.fee ? html`<div class="tiny faint">${money(w.amount, w.currency)} minus ${money(w.fee, w.currency)} transfer fee</div>` : ""}</div><span class="small faint">${timeAgo(w.createdAt)}</span></div>
    <div class="small" style="margin-top:8px"><b>${w.accountName}</b> · ${w.bankName} · ${w.accountNumber}</div>
    <div class="small muted">${w.username} (${w.email})</div>
    <div class="grid-3" style="margin-top:12px"><button class="btn danger sm" data-reject="${w.id}">Reject</button><button class="btn secondary sm" data-manual="${w.id}">Mark paid</button><button class="btn primary sm" data-approve="${w.id}">Send now</button></div>
    <p class="tiny faint" style="margin-top:8px">"Send now" pays through Paystack or Flutterwave automatically. "Mark paid" is for when you sent the bank transfer yourself.</p>
  </div>`)}</div>`);
  bindSeg();
  bindManual(body, list, redraw);
  body.querySelectorAll('[data-approve]').forEach((b) => (b.onclick = async () => {
    const w = list.find((x) => x.id === b.dataset.approve);
    if (await confirmSheet({ title: 'Send ' + money(w.payout ?? w.amount, w.currency) + '?', message: `The money is transferred to ${w.accountName} (${w.bankName}).`, confirm: 'Approve & send' }))
      busy(b, async () => {
        try { await post(`/admin/withdrawals/${w.id}/approve`); toast('Transfer started'); redraw(); }
        catch (e) { sheet(String(html`${sheetHead('Transfer refused')}<div class="notice danger">${ic('alert')}<div class="small">${e.message}</div></div><div class="sheet-actions"><button class="btn secondary block" data-close>Close</button></div>`), { label: 'Transfer refused' }); }
      });
  }));
  body.querySelectorAll('[data-reject]').forEach((b) => (b.onclick = () => {
    sheet(String(html`${sheetHead('Reject withdrawal')}<form id="rj"><label class="field"><span class="label">Reason shown to the player</span>
      <input class="input" name="reason" required placeholder="e.g. Account name doesn't match your profile"></label>
      <div class="sheet-actions"><button class="btn danger block">Reject & refund</button></div></form>`), {
      onMount(root, close) {
        root.querySelector('#rj').onsubmit = (e) => {
          e.preventDefault();
          busy(e.target.querySelector('button'), async () => { await post(`/admin/withdrawals/${b.dataset.reject}/reject`, { reason: new FormData(e.target).get('reason') }); close(); toast('Rejected and refunded'); redraw(); });
        };
      },
    });
  }));
}

function bindManual(body, list, redraw) {
  body.querySelectorAll('[data-manual]').forEach((b) => (b.onclick = () => {
    const w = list.find((x) => x.id === b.dataset.manual);
    sheet(String(html`${sheetHead('Mark as paid', money(w.payout ?? w.amount, w.currency) + ' to ' + w.accountName)}
      <div class="notice warn">${ic('alert')}<div class="small">Only do this <b>after</b> you have sent <b>${money(w.payout ?? w.amount, w.currency)}</b> to
        <b>${w.accountName}</b>, ${w.bankName} ${w.accountNumber}. The player is told the money has been sent.</div></div>
      <form id="mp" style="margin-top:14px"><label class="field"><span class="label">Bank transfer reference</span>
        <input class="input" name="note" required minlength="3" placeholder="e.g. session ID from your bank app"></label>
        <div class="sheet-actions"><button class="btn primary block">Confirm paid</button></div></form>`), {
      onMount(root, close) {
        root.querySelector('#mp').onsubmit = (e) => {
          e.preventDefault();
          busy(e.target.querySelector('button'), async () => {
            await post(`/admin/withdrawals/${w.id}/mark-paid`, { note: new FormData(e.target).get('note') });
            close(); toast('Marked as paid. The player has been notified.'); redraw();
          });
        };
      },
    });
  }));
}

async function tournaments(body, redraw) {
  const { tournaments: list } = await get('/tournaments');
  body.innerHTML = String(html`<button class="btn primary block" id="new">${ic('plus')} Create tournament</button>
    <div class="list" style="margin-top:16px">${list.length ? list.map((t) => html`<div class="list-row" data-item="${t.id}">
      <div class="grow"><div class="h3">${t.name}</div><div class="small muted">${t.hostId ? `hosted by ${t.hostName} (pool ${money(t.hostPool, t.currency)}, fee ${money(t.hostFee, t.currency)}) · ` : ''}${t.format} · ${t.gameName} · ${t.playerCount}/${t.maxPlayers} · ${t.entryFee ? money(t.entryFee, t.currency) : t.fixedPrizes ? '1st ' + money(t.fixedPrizes.GHS?.[0] ?? t.fixedPrizes.NGN?.[0] ?? 0, t.fixedPrizes.GHS ? 'GHS' : 'NGN') : 'free'} · ${t.status}</div></div>
      <div class="row" style="gap:6px;flex:none">${['open', 'active'].includes(t.status) ? html`<button class="btn secondary sm" data-manage="${t.id}">Manage</button>` : ''}
      ${t.status === 'open' ? html`<button class="btn danger sm" data-cancel="${t.id}">Cancel</button>` : html`<a class="btn secondary sm" href="/tournaments/${t.id}">View</a>`}</div></div>`) : html`<div class="list-row muted">No tournaments yet</div>`}</div>`);
  body.querySelectorAll('[data-manage]').forEach((b) => (b.onclick = () => manageCup(list.find((t) => t.id === b.dataset.manage), redraw)));

  body.querySelectorAll('[data-cancel]').forEach((b) => (b.onclick = async () => {
    if (await confirmSheet({ title: 'Cancel tournament?', message: 'Everyone who joined gets their entry back.', confirm: 'Cancel tournament', danger: true }))
      busy(b, async () => { await del('/admin/tournaments/' + b.dataset.cancel); toast('Tournament cancelled'); redraw(); });
  }));
  body.querySelector('#new').onclick = () => {
    let game = store.get().games[0].id;
    let format = 'knockout';
    const staking = store.get().stakingEnabled;
    // Suggested fixed prizes (major units) at about ₵1 = ₦115. Each paid seat is
    // worth about ₦1,800 (₵15); these keep prizes near half of that with 75% paid seats.
    const PRESETS = {
      knockout: { 8: [[50], [5800]], 16: [[100], [11500]], 32: [[150], [17300]], 64: [[300], [34500]] },
      swiss: { 8: [[30, 12, 8], [3500, 1400, 900]], 16: [[60, 25, 15], [7000, 2900, 1700]], 32: [[100, 50, 30], [11500, 5800, 3500]], 64: [[150, 90, 60], [17300, 10400, 6900]] },
      league: { 8: [[30, 12, 8], [3500, 1400, 900]], 16: [[60, 25, 15], [7000, 2900, 1700]] },
      ffa: { 8: [[150], [16000]], 12: [[200], [23000]], 20: [[300], [34500]] },
    };
    const NAMES = { 'swiss-32': 'Top Player', 'swiss-64': 'End-of-Month Platter', 'knockout-64': 'End-of-Month Platter' };
    sheet(String(html`${sheetHead('Create tournament', 'Fixed prizes in cedis and naira, paid by CrestArena')}
      <form id="ct">
        <label class="field"><span class="label">Name</span><input class="input" name="name" required maxlength="60" placeholder="e.g. Friday Night Cup"></label>
        <div class="field"><span class="label">Game</span><div id="g">${gameChips(game)}</div></div>
        <div class="field"><span class="label">Format</span><div class="seg" id="fmt"></div>
          <p class="hint" id="fmt-hint"></p></div>
        <div class="field" id="team-field"><span class="label">Played as</span><div class="seg" id="tsize"></div>
          <p class="hint" id="team-hint"></p></div>
        <div id="settings-slot"></div>
        <label class="field" id="when-field"><span class="label">When does it start?</span><select class="select" name="when">
          <option value="time" selected>At a set day and time</option><option value="full">As soon as it's full</option></select></label>
        <label class="field" id="starts-field"><span class="label">Start time (your local time)</span><input class="input" type="datetime-local" name="startsAt">
          <span class="hint" id="starts-hint"></span></label>
        <label class="check" id="checkin-field" style="margin-top:10px"><input type="checkbox" name="checkin" checked><span>Players must check in (30 minutes before the start). No-shows lose their spot to the waitlist.</span></label>
        <div class="grid-2" style="margin-top:14px">
          <label class="field"><span class="label" id="max-label">Players</span><select class="select" name="max"><option>4</option><option selected>8</option><option>16</option><option>32</option><option>64</option></select></label>
          <label class="field" style="margin-top:0" id="hours-field"><span class="label">Hours per round</span><input class="input num" name="hours" inputmode="numeric" value="24"></label></div>
        <div class="grid-2" style="margin-top:14px">
          <label class="field"><span class="label"><span class="per-player" hidden>Each player's prize</span><span class="per-solo">Prizes</span> ₵ (1st, 2nd, …)</span><input class="input" name="ghs" required></label>
          <label class="field" style="margin-top:0"><span class="label"><span class="per-player" hidden>Each player's prize</span><span class="per-solo">Prizes</span> ₦ (1st, 2nd, …)</span><input class="input" name="ngn" required></label></div>
        <div class="grid-2" style="margin-top:14px" id="mvp-field" hidden>
          <label class="field"><span class="label">MVP gets ₵ (0 = no MVP)</span><input class="input num" name="mvpGhs" inputmode="decimal" value="0"></label>
          <label class="field" style="margin-top:0"><span class="label">MVP gets ₦</span><input class="input num" name="mvpNgn" inputmode="decimal" value="0"></label></div>
        <div class="grid-2" style="margin-top:14px">
          <label class="field"><span class="label">Early sign-up (hours, 0 = none)</span><input class="input num" name="early" inputmode="numeric" value="12"></label>
          <label class="field" style="margin-top:0"><span class="label">Early sign-up for</span><select class="select" name="earlyTier"><option value="pro">All members</option><option value="elite">Elite only</option></select></label></div>
        <label class="field" id="free-field"><span class="label">Free-plan seats (max)</span><input class="input num" name="freeSeats" inputmode="numeric"></label>
        <p class="hint" id="free-hint">Default 25% of seats. Free players still get in, but most seats go to members so the prizes stay affordable.</p>
        ${staking ? html`<label class="field"><span class="label">Entry fee (₦, 0 = prize tournament)</span><input class="input num" name="fee" inputmode="numeric" value="0"></label>` : ''}
        <p class="hint">Every player uses one monthly entry. Prizes are the same for everyone and don't depend on how many members paid.</p>
        <div class="sheet-actions"><button class="btn primary block" type="submit">Create</button></div></form>`), {
      onMount(root, close) {
        const f = root.querySelector('#ct');
        const hint = root.querySelector('#fmt-hint');
        const EXTRA = {
          knockout: ' Pays up to 3 places.',
          swiss: ' Rounds: 8 players 3, 16: 4, 32: 5, 64: 6. Top 3 by points win.',
          league: ' Up to 20 players.',
        };
        const fmtHint = () => (cupFormats(game).find((x) => x[0] === format)?.[2] || '') + (EXTRA[format] || '');
        let readSettings = () => null;
        let teamSize = 1;
        const shape = () => {
          const fmts = cupFormats(game).filter(([id]) => id !== 'ffa' || gameInfo(game).ffa);
          if (!fmts.some(([id]) => id === format)) format = fmts[0][0];
          const seg = root.querySelector('#fmt');
          seg.innerHTML = String(html`${fmts.map(([id, label]) => html`<button type="button" data-f="${id}" class="${id === format ? 'active' : ''}">${label}</button>`)}`);
          seg.querySelectorAll('[data-f]').forEach((b) => (b.onclick = () => {
            format = b.dataset.f;
            shape();
            if (format === 'league' && +f.max.value > 16) f.max.value = '8';
            preset();
          }));
          const tsizes = format === 'ffa' ? [] : (gameInfo(game).teamSizes || []);
          if (!tsizes.includes(teamSize)) teamSize = 1;
          root.querySelector('#team-field').hidden = !tsizes.length;
          const ts = root.querySelector('#tsize');
          ts.innerHTML = String(html`${[1, ...tsizes].map((n) => html`<button type="button" data-ts="${n}" class="${n === teamSize ? 'active' : ''}">${n === 1 ? '1v1' : `${n}v${n} teams`}</button>`)}`);
          ts.querySelectorAll('[data-ts]').forEach((b) => (b.onclick = () => { teamSize = +b.dataset.ts; shape(); preset(); }));
          const team = teamSize > 1;
          root.querySelector('#team-hint').textContent = team ? `Captains enter a saved team of ${teamSize}; solo players are grouped into "Mix" teams. Prizes are per player. Pick the MVP after the final.` : '';
          root.querySelector('#max-label').textContent = team ? 'Teams' : 'Players';
          root.querySelectorAll('.per-player').forEach((e) => (e.hidden = !team));
          root.querySelectorAll('.per-solo').forEach((e) => (e.hidden = team));
          root.querySelector('#mvp-field').hidden = !team;
          root.querySelector('#free-field').hidden = team;
          root.querySelector('#free-hint').hidden = team;
          const sizes = format === 'ffa' ? ffaSizes(game) : team ? [2, 4, 8, 16, 32] : [4, 8, 16, 32, 64];
          const cur = +f.max.value;
          f.max.innerHTML = sizes.map((n) => `<option ${n === (sizes.includes(cur) ? cur : team ? 2 : 8) ? 'selected' : ''}>${n}</option>`).join('');
          root.querySelector('#hours-field').hidden = format === 'ffa';
          // Free-for-All always has a start time; other cups choose, so a cup
          // never starts by surprise the moment it fills.
          const full = format !== 'ffa' && f.when.value === 'full';
          root.querySelector('#when-field').hidden = format === 'ffa';
          root.querySelector('#starts-field').hidden = full;
          root.querySelector('#starts-hint').textContent = format === 'ffa'
            ? 'Players get a reminder 15 minutes before. At start time, post the Room ID on the cup page.'
            : 'The cup waits for this time, then starts by itself. Players get a countdown each day and a reminder 15 minutes before.';
          root.querySelector('#checkin-field').hidden = format === 'ffa' || full;
          root.querySelector('#settings-slot').innerHTML = hasSettings(game) ? String(settingsPicker(game, format === 'ffa' ? 'ffa' : `${teamSize}v${teamSize}`)) : '';
          readSettings = bindSettingsPicker(root, game);
        };
        const preset = () => {
          const p = teamSize > 1 ? null : PRESETS[format]?.[f.max.value];
          if (p) { f.ghs.value = p[0].join(', '); f.ngn.value = p[1].join(', '); }
          hint.textContent = fmtHint();
          f.freeSeats.value = format === 'ffa' ? f.max.value : Math.max(1, Math.floor(+f.max.value / 4));
          if (format === 'ffa') f.early.value = 0;
          const suggested = NAMES[format + '-' + f.max.value];
          if (suggested && !f.name.value) f.name.value = suggested;
          if (+f.max.value === 64) f.earlyTier.value = 'elite';
        };
        const bindG = () => root.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => { game = b.dataset.game; root.querySelector('#g').innerHTML = String(gameChips(game)); bindG(); shape(); preset(); }));
        bindG();
        f.max.onchange = preset;
        f.when.onchange = shape;
        shape();
        preset();
        const list = (s) => s.split(',').map((x) => Math.round(parseFloat(x) * 100)).filter((x) => x > 0);
        f.onsubmit = (e) => {
          e.preventDefault();
          const num = (k) => parseFloat(f[k]?.value) || 0;
          const ghs = list(f.ghs.value);
          const ngn = list(f.ngn.value);
          if (ghs.length !== ngn.length) return toast('Give the same number of prizes in cedis and naira', 'err');
          busy(f.querySelector('[type=submit]'), async () => {
            const atTime = format === 'ffa' || f.when.value === 'time';
            if (atTime && !f.startsAt.value) throw new Error('Pick the start time');
            if (!atTime) f.startsAt.value = '';
            await post('/admin/tournaments', {
              name: f.name.value, game, format, maxPlayers: num('max'), roundHours: num('hours'), earlyHours: num('early'),
              earlyTier: f.earlyTier.value, freeSeats: num('freeSeats'),
              entryFee: Math.round(num('fee') * 100), prizes: { GHS: ghs, NGN: ngn },
              settings: readSettings(),
              teamSize,
              mvpPrizes: teamSize > 1 && num('mvpGhs') > 0 ? { GHS: [Math.round(num('mvpGhs') * 100)], NGN: [Math.round(num('mvpNgn') * 100)] } : undefined,
              startsAt: f.startsAt.value ? new Date(f.startsAt.value).toISOString() : undefined,
              checkin: format !== 'ffa' && !!f.startsAt.value && f.checkin.checked,
            });
            close(); toast('Tournament created'); redraw();
          });
        };
      },
    });
  };
}

async function users(body) {
  body.innerHTML = String(html`<form id="us" class="row" role="search"><input class="input grow" name="q" placeholder="Name, email, game ID or user ID" aria-label="Search players" autocomplete="off" spellcheck="false">
      <button class="btn secondary" aria-label="Search">${ic('search')}</button></form>
    <div class="chips" style="margin-top:10px" id="us-sort">${[['', 'Best match'], ['new', 'Newest'], ['balance', 'Highest balance'], ['name', 'A–Z']].map(([k, l]) => html`<button type="button" class="chip ${k === '' ? 'active' : ''}" data-sort="${k}">${l}</button>`)}</div>
    <div id="us-count" class="tiny faint" style="margin-top:8px"></div><div id="res" style="margin-top:8px"></div>`);
  const res = body.querySelector('#res');
  const form = body.querySelector('#us');
  let sort = '', list = [], total = 0, seq = 0;
  const row = (u) => html`<div class="list-row">
      ${avatar(u.username, u.avatarUrl, "sm")}
      <a class="grow" href="/admin/users/${u.id}" style="color:inherit;min-width:0"><div class="h3 ellipsis">${u.username}${u.isAdmin ? ' (admin)' : ''}</div><div class="small muted ellipsis">${u.email}</div><div class="tiny faint ellipsis">Joined ${timeAgo(u.createdAt)}</div></a>
      <div style="text-align:right;flex-shrink:0"><b class="num">${money(u.balance, u.currency)}</b><br>${can('money') ? html`<button class="link-btn small" data-adj="${u.id}" data-cur="${u.currency}">Adjust</button>` : ''}${u.avatarUrl ? html`<br><button class="link-btn small danger-text" data-unphoto="${u.id}">Remove photo</button>` : ""}</div></div>`;
  const draw = () => {
    const q = form.q.value.trim();
    body.querySelector('#us-count').textContent = total ? `${total} player${total === 1 ? '' : 's'}${q ? ` matching "${q}"` : ''}` : '';
    res.innerHTML = String(list.length ? html`<div class="list">${list.map(row)}</div>
      ${list.length < total ? html`<button class="btn secondary block" id="us-more" style="margin-top:12px">Show more (${total - list.length} left)</button>` : ''}`
      : html`<div class="card flat">${empty('search', 'No players found', 'Try fewer letters, or search an email or game ID.')}</div>`);
    res.querySelector('#us-more')?.addEventListener('click', (e) => busy(e.currentTarget, () => load(true)));
    res.querySelectorAll("[data-unphoto]").forEach((b) => (b.onclick = async () => {
      if (await confirmSheet({ title: "Remove this photo?", message: "The player is notified and can upload a different one.", confirm: "Remove photo", danger: true }))
        busy(b, async () => { await del("/admin/users/" + b.dataset.unphoto + "/avatar"); toast("Photo removed"); load(); });
    }));
    res.querySelectorAll('[data-adj]').forEach((b) => (b.onclick = () => {
      sheet(String(html`${sheetHead('Adjust balance')}<form id="adj">
        <label class="field"><span class="label">Amount (${b.dataset.cur}, negative to deduct)</span><input class="input num" name="amt" required inputmode="decimal"></label>
        <label class="field"><span class="label">Reason (logged)</span><input class="input" name="reason" required minlength="5"></label>
        <div class="sheet-actions"><button class="btn primary block">Apply</button></div></form>`), {
        onMount(root, close) {
          root.querySelector('#adj').onsubmit = (ev) => {
            ev.preventDefault();
            const f = new FormData(ev.target);
            busy(ev.target.querySelector('button'), async () => {
              await post('/admin/balance', { userId: b.dataset.adj, amount: Math.round(parseFloat(f.get('amt')) * 100), reason: f.get('reason') });
              close(); toast('Balance adjusted'); load();
            });
          };
        },
      });
    }));
  };
  // more = add the next page; otherwise start again (new text or sort).
  const load = async (more = false) => {
    const mine = ++seq;
    const q = form.q.value.trim();
    const d = await get(`/admin/users?q=${encodeURIComponent(q)}&sort=${sort}&offset=${more ? list.length : 0}`);
    if (mine !== seq) return; // a newer search started while this one was loading
    list = more ? [...list, ...d.users] : d.users;
    total = d.total ?? list.length;
    draw();
  };
  let timer;
  form.q.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(load, 250); });
  form.onsubmit = (e) => { e.preventDefault(); clearTimeout(timer); load(); };
  body.querySelectorAll('[data-sort]').forEach((b) => (b.onclick = () => {
    sort = b.dataset.sort;
    body.querySelectorAll('[data-sort]').forEach((x) => x.classList.toggle('active', x === b));
    load();
  }));
  load();
}

async function ocr(body) {
  let game = store.get().games[0].id;
  body.innerHTML = String(html`<div class="card"><div class="h3">Test the screenshot reader</div>
    <p class="small muted" style="margin-top:4px">Nothing is saved and no match is affected.</p>
    <form id="ot" style="margin-top:14px"><div id="g">${gameChips(game)}</div>
      <div class="grid-2" style="margin-top:14px"><label class="field"><span class="label">Player 1 name</span><input class="input" name="player1"></label>
      <label class="field" style="margin-top:0"><span class="label">Player 2 name</span><input class="input" name="player2"></label></div>
      <label class="field"><span class="label">Screenshot</span><input class="input" type="file" name="image" accept="image/*" required style="padding-top:12px"></label>
      <button class="btn primary block" style="margin-top:14px">${ic('zap')} Analyze</button></form>
    <div id="out" style="margin-top:14px"></div></div>`);
  const bindG = () => body.querySelectorAll('[data-game]').forEach((b) => (b.onclick = () => { game = b.dataset.game; body.querySelector('#g').innerHTML = String(gameChips(game)); bindG(); }));
  bindG();
  body.querySelector('#ot').onsubmit = (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    fd.append('game', game);
    busy(e.target.querySelector('button'), async () => {
      const r = await upload('/admin/ocr-test', fd);
      body.querySelector('#out').innerHTML = String(html`<div class="notice ${r.verdict === 'accepted' ? 'brand' : 'danger'}">${ic(r.verdict === 'accepted' ? 'checkCircle' : 'xCircle')}<div><b>${r.verdict}</b></div></div>
        <pre style="white-space:pre-wrap;font-size:13px;color:var(--text-2);margin-top:12px">${JSON.stringify(r.ocr, null, 2)}</pre>`);
    });
  };
}

// Complaints from players: read, reply, close.
let supportStatus = 'open';
async function support(body, redraw) {
  let status = supportStatus;
  supportStatus = 'open';
  const draw = async () => {
    const { tickets, categories } = await get('/admin/support?status=' + status);
    body.innerHTML = String(html`<div class="seg" role="tablist">${[['open', 'Open'], ['answered', 'Answered'], ['closed', 'Closed']].map(([k, l]) => html`<button data-st="${k}" class="${k === status ? 'active' : ''}">${l}</button>`)}</div>
      <div class="stack" style="margin-top:14px">${tickets.length ? tickets.map((t) => html`<div class="card" data-item="${t.id}">
        <div class="row between"><span class="badge">${categories[t.category] || t.category}</span><span class="small faint">${timeAgo(t.createdAt)}</span></div>
        <div class="h3" style="margin-top:10px">${t.subject}</div>
        <div class="small muted">${t.username} · ${t.email}${t.refId ? ' · ref ' + t.refId : ''}</div>
        <p style="margin-top:10px;white-space:pre-wrap">${t.message}</p>
        ${t.adminReply ? html`<div class="notice" style="margin-top:10px">${ic('send')}<div class="small"><b>Your reply:</b> ${t.adminReply}</div></div>` : ''}
        <div class="row" style="gap:8px;margin-top:12px"><button class="btn primary sm" data-reply="${t.id}">${ic('send')} Reply</button></div>
      </div>`) : html`<div class="card flat">${empty('checkCircle', 'Nothing here', 'No ' + status + ' messages.')}</div>`}</div>`);
    body.querySelectorAll('[data-st]').forEach((b) => (b.onclick = () => { status = b.dataset.st; draw(); }));
    body.querySelectorAll('[data-reply]').forEach((b) => (b.onclick = () => reply(tickets.find((t) => t.id === b.dataset.reply))));
  };
  function reply(t) {
    sheet(String(html`${sheetHead('Reply to ' + t.username, t.subject)}
      <form id="rp"><textarea class="input" name="reply" rows="5" required placeholder="Your reply (the player gets a notification)"></textarea>
        <label class="row" style="gap:8px;margin-top:12px"><input type="checkbox" name="close" checked> Mark as resolved</label>
        <div class="sheet-actions"><button class="btn primary block">Send reply</button></div></form>`), {
      onMount(root, close) {
        root.querySelector('#rp').onsubmit = (e) => {
          e.preventDefault();
          const f = e.target;
          busy(f.querySelector('button'), async () => {
            await post('/admin/support/' + t.id + '/reply', { reply: f.reply.value, close: f.close.checked });
            close(); toast('Reply sent'); draw();
          });
        };
      },
    });
  }
  await draw();
}

// Money per currency: what players are owed vs what came in/out, the rate,
// active providers, and moving a player's wallet after a complaint.
async function moneyTab(body) {
  const d = await get('/admin/money');
  const fmt = money;
  body.innerHTML = String(html`<div class="small muted">Rate: ₵1 = ₦${(d.ngnPerGhs || 0).toFixed(2)} · exchange margin ${d.marginPct}% · providers NGN: ${(d.providers.NGN || []).join(' → ') || 'none'}, GHS: ${(d.providers.GHS || []).join(' → ') || 'none'}</div>
    <div class="stack" style="margin-top:14px">${d.currencies.map((r) => html`<div class="card">
      <div class="h3">${r.currency}</div>
      <div class="list" style="margin-top:10px">
        <div class="list-row"><div class="grow muted">Owed: player wallets</div><b class="num">${fmt(r.wallets, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">Owed: withdrawals waiting</div><b class="num">${fmt(r.pendingPayouts, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">In (30 days): memberships</div><b class="num brand-text">${fmt(r.memberships30d, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">Out (30 days): prizes</div><b class="num">${fmt(r.prizes30d, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">Out (30 days): cashback</div><b class="num">${fmt(r.cashback30d, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">Out (30 days): withdrawals sent</div><b class="num">${fmt(r.paidOut30d, r.currency)}</b></div>
        <div class="list-row"><div class="grow muted">Top-ups paid in the other currency</div><b class="num">${fmt(r.crossCurrency30, r.currency)}</b></div>
      </div>
      <p class="tiny faint" style="margin-top:8px">Keep at least "owed" in this currency across your Paystack/Flutterwave balances and bank.</p>
    </div>`)}</div>
    <form class="card" id="mv" style="margin-top:14px">
      <div class="h3">Move a player's wallet</div>
      <p class="small muted">After a complaint (e.g. they moved country). Converts the balance at today's rate less the margin; skips the 30/90-day rules.</p>
      <label class="field"><span class="label">User ID</span><input class="input" name="uid" required placeholder="From the Users tab"></label>
      <label class="field"><span class="label">New currency</span><select class="select" name="cur"><option>NGN</option><option>GHS</option></select></label>
      <button class="btn secondary block" style="margin-top:12px">Move wallet</button>
    </form>`);
  body.querySelector('#mv').onsubmit = async (e) => {
    e.preventDefault();
    const f = e.target;
    if (!(await confirmSheet({ title: 'Move this wallet?', message: `Convert ${f.uid.value}'s balance to ${f.cur.value}.`, confirm: 'Move wallet' }))) return;
    busy(f.querySelector('button'), async () => {
      const r = await post(`/admin/users/${encodeURIComponent(f.uid.value.trim())}/currency`, { currency: f.cur.value });
      toast(`Done. New balance ${money(r.balance, f.cur.value)}`);
      f.reset();
    });
  };
}

// ── Admins (owner only): who can help run CrestArena, and what they can do ──
const PERM_INFO = {
  cups: ['Cups', 'Create, edit and cancel cups, post Room IDs, enter Free-for-All results, sponsors'],
  disputes: ['Disputes', 'Disputed matches, screenshots and chats; set the score or cancel'],
  withdrawals: ['Withdrawals', 'Approve, reject and mark paid (up to the limit below)'],
  support: ['Complaints', 'Read and answer player complaints'],
  users: ['Players', 'See players and remove offensive photos'],
  clips: ['Clips', 'Review, feature and reward gameplay clips'],
  money: ['Money', 'Revenue, wallet changes, refunds and withdrawals of any size'],
};
const ACTIONS = { admin_set: 'set admin powers', admin_removed: 'removed admin', withdrawal_approved: 'approved withdrawal', withdrawal_rejected: 'rejected withdrawal',
  withdrawal_marked_paid: 'marked withdrawal paid', wallet_adjusted: 'adjusted a wallet', test_payment_removed: 'removed a test payment' };

async function adminsTab(body, redraw) {
  const { admins, log, perms, withdrawalLimit, ownerId } = await get('/admin/admins');
  const limit = `${money(withdrawalLimit.NGN, 'NGN')} / ${money(withdrawalLimit.GHS, 'GHS')}`;
  body.innerHTML = String(html`
    <button class="btn primary block" id="add-admin">${ic('plus')} Add an admin</button>
    <div class="list" style="margin-top:14px">${admins.map((a) => html`<div class="list-row" style="align-items:flex-start">
      <div class="icon-tile ${a.userId === ownerId ? 'brand' : ''}">${ic(a.userId === ownerId ? 'crown' : 'shield')}</div>
      <div class="grow" style="min-width:0"><div class="h3 ellipsis">${a.username || 'Player'}${a.userId === ownerId ? ' (you, owner)' : ''}</div>
        <div class="small muted ellipsis">${a.email}</div>
        <div class="tiny faint" style="margin-top:4px">${a.userId === ownerId ? 'Everything' : a.perms.map((p) => PERM_INFO[p]?.[0] || p).join(' · ')}</div></div>
      ${a.userId === ownerId ? '' : html`<div style="text-align:right;flex:none"><button class="link-btn small" data-edit="${a.userId}">Edit</button><br>
        <button class="link-btn small danger-text" data-remove="${a.userId}">Remove</button></div>`}</div>`)}</div>
    <p class="hint">Admins must verify their email before their powers work. Only you can add or remove admins. Admins without "Money" can approve withdrawals up to ${limit}.</p>
    <div class="h3" style="margin-top:22px">Recent admin actions</div>
    <div class="list" style="margin-top:10px">${log.length ? log.map((e) => html`<div class="list-row"><div class="grow" style="min-width:0">
      <div class="small"><b>${e.actor}</b> ${ACTIONS[e.action] || e.action}</div><div class="tiny faint ellipsis">${e.detail || e.target}</div></div>
      <span class="tiny faint" style="flex:none">${timeAgo(e.createdAt)}</span></div>`) : html`<div class="list-row muted small">Nothing yet</div>`}</div>`);

  const open = (a) => sheet(String(html`${sheetHead(a ? 'Edit admin' : 'Add an admin', a ? (a.username || a.email) : 'They need a CrestArena account with a verified email')}
    <form id="adm">
      ${a ? '' : html`<label class="field"><span class="label">Their email or username</span><input class="input" name="who" required autocomplete="off" autocapitalize="none" spellcheck="false" placeholder="name@gmail.com"></label>`}
      <div class="field"><span class="label">What can they do?</span>
        <div class="stack" style="gap:10px">${perms.map((p) => html`<label class="check"><input type="checkbox" name="perm" value="${p}" ${(a ? a.perms.includes(p) : p !== 'money') ? 'checked' : ''}>
          <span><b>${PERM_INFO[p]?.[0] || p}</b><br><span class="small muted">${PERM_INFO[p]?.[1] || ''}</span></span></label>`)}</div></div>
      <div class="notice warn" style="margin-top:12px">${ic('alert')}<div class="small">Only give <b>Money</b> to someone you'd trust with the company bank account.</div></div>
      <div class="sheet-actions"><button class="btn primary block" type="submit">${a ? 'Save' : 'Add admin'}</button></div>
    </form>`), {
    label: 'Admin',
    onMount(root, close) {
      const f = root.querySelector('#adm');
      f.onsubmit = (e) => {
        e.preventDefault();
        const chosen = [...f.querySelectorAll('[name=perm]:checked')].map((x) => x.value);
        busy(f.querySelector('[type=submit]'), async () => {
          const { admin: added } = await post('/admin/admins', { who: a ? a.userId : f.who.value, perms: chosen });
          close();
          toast(a ? 'Saved' : `${added.username || added.email} is now an admin. They'll get a notification.`);
          redraw();
        });
      };
    },
  });
  body.querySelector('#add-admin').onclick = () => open(null);
  body.querySelectorAll('[data-edit]').forEach((b) => (b.onclick = () => open(admins.find((x) => x.userId === b.dataset.edit))));
  body.querySelectorAll('[data-remove]').forEach((b) => (b.onclick = async () => {
    const a = admins.find((x) => x.userId === b.dataset.remove);
    if (await confirmSheet({ title: `Remove ${a.username || a.email}?`, message: 'They lose all admin access straight away.', confirm: 'Remove admin', danger: true }))
      busy(b, async () => { await del('/admin/admins/' + a.userId); toast('Admin removed'); redraw(); });
  }));
}

// ── Online now ─────────────────────────────────────────────────────
// Updates by itself every 10 s, but only changes the rows that changed (no
// page jump). Star a player to get a phone alert when they come online.
let onlineTimer = null;
async function onlineTab(body) {
  clearInterval(onlineTimer);
  body.innerHTML = String(html`<div class="row between" style="margin-bottom:12px"><div class="h2"><i class="live-dot on"></i> <span id="on-count">…</span> online now</div><span class="tiny faint">Live</span></div>
    <div id="on-watch"></div>
    <div class="list" id="on-list">${skeleton(56, 3)}</div>
    <p class="tiny faint" style="margin-top:10px">${ic('star')} Star a player to get a phone alert when they open the app.</p>`);
  let last = '';
  let watched = new Set();
  const row = (o) => html`<div class="list-row online-row" data-uid="${o.userId}">
      <a class="grow" href="/admin/users/${o.userId}" style="min-width:0;color:inherit"><div class="h3 ellipsis">${o.username || 'Player'} <span class="tiny faint">${o.country || ''}</span></div>
        <div class="small muted ellipsis">${o.path || '—'} · ${o.device || 'app'}${o.devices > 1 ? ` · ${o.devices} devices` : ''}</div></a>
      <span class="tiny faint">${o.since && !o.since.startsWith('0001') ? timeAgo(o.since) : ''}</span>
      <button class="icon-btn star-btn ${watched.has(o.userId) ? 'on' : ''}" data-star="${o.userId}" aria-label="Alert me when online">${ic('star')}</button></div>`;
  const draw = async () => {
    if (!body.isConnected) { clearInterval(onlineTimer); return; }
    const { online, count, watch = [] } = await get('/admin/online');
    const sig = JSON.stringify([online.map((o) => [o.userId, o.path, o.device, o.devices]), watch]);
    if (sig === last) return; // nothing changed: leave the page alone
    last = sig;
    watched = new Set(watch.map((w) => w.userId));
    body.querySelector('#on-count').textContent = count;
    body.querySelector('#on-watch').innerHTML = String(watch.length ? html`<div class="card flat" style="margin-bottom:12px;padding:12px"><div class="small muted" style="margin-bottom:8px">${ic('star')} Your watch list</div>
      <div class="chips">${watch.map((w) => html`<a class="chip ${w.online ? 'active' : ''}" href="/admin/users/${w.userId}"><span class="live-dot ${w.online ? 'on' : ''}"></span> ${w.username}</a>`)}</div></div>` : '');
    const list = body.querySelector('#on-list');
    if (!online.length) { list.innerHTML = String(html`<div class="list-row muted small">Nobody is online right now</div>`); return; }
    // Patch rows in place: keep existing ones, add new ones, drop people who left.
    const want = new Map(online.map((o) => [o.userId, o]));
    list.querySelectorAll(':scope > :not(.online-row)').forEach((n) => n.remove());
    list.querySelectorAll('.online-row').forEach((n) => { if (!want.has(n.dataset.uid)) n.remove(); });
    online.forEach((o, i) => {
      const tmp = document.createElement('div'); tmp.innerHTML = String(row(o));
      const fresh = tmp.firstElementChild;
      const cur = list.querySelector(`.online-row[data-uid="${CSS.escape(o.userId)}"]`);
      if (cur) { if (cur.innerHTML !== fresh.innerHTML) cur.replaceWith(fresh); }
      else list.insertBefore(fresh, list.children[i] || null);
    });
  };
  body.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-star]'); if (!b) return;
    const on = !b.classList.contains('on');
    b.classList.toggle('on', on);
    try { await post(`/admin/users/${b.dataset.star}/watch`, { on }); toast(on ? "Starred. You'll get an alert when they come online." : 'Removed from your watch list'); last = ''; draw(); }
    catch (err) { b.classList.toggle('on', !on); toast(err.message, 'err'); }
  });
  await draw();
  onlineTimer = setInterval(() => { if (document.visibilityState === 'visible') draw().catch(() => {}); }, 10000);
}

// ── Owner switches + broadcast ─────────────────────────────────────
const SWITCHES = [
  ['bounty_enabled', 'Bounty matches', 'Players can post bounties (prize + hosting fee).'],
  ['host_cups_enabled', 'Player-hosted cups', 'Players can host cups with their own prize pool.'],
  ['teams_enabled', 'Team matches', '2v2 to 5v5 challenges.'],
  ['holidays_enabled', 'Holiday effects', 'Holiday logo, snow and hidden gifts on holiday dates.'],
  ['clips_enabled', 'Clips', 'Players can upload gameplay clips for prizes.'],
];
async function switchesTab(body, redraw) {
  const { settings: s } = await get('/admin/settings');
  body.innerHTML = String(html`<div class="list">${SWITCHES.map(([k, t, d]) => html`<div class="list-row"><div class="grow"><div class="h3">${t}</div><div class="small muted">${d}</div></div>
      <label class="switch"><input type="checkbox" data-sw="${k}" ${s[k] ? 'checked' : ''} aria-label="${t}"><span></span></label></div>`)}</div>
    <form id="notice" class="card" style="margin-top:16px"><div class="h3">Notice banner</div><p class="small muted" style="margin:4px 0 10px">Shown at the top of the app for everyone. Leave empty to hide.</p>
      <input class="input" name="notice" maxlength="160" value="${s.notice || ''}" placeholder="e.g. Maintenance tonight 11pm–11:30pm"><button class="btn secondary block" style="margin-top:10px">Save notice</button></form>
    <form id="bc" class="card" style="margin-top:16px"><div class="h3">Message everyone</div><p class="small muted" style="margin:4px 0 10px">A notification (and phone push) to every player. Use sparingly.</p>
      <label class="field" style="margin-top:0"><span class="label">Who</span><select class="select" name="country"><option value="">Everyone</option><option value="NG">Nigeria</option><option value="GH">Ghana</option></select></label>
      <label class="field"><span class="label">Title</span><input class="input" name="title" maxlength="80" required></label>
      <label class="field"><span class="label">Message</span><textarea class="textarea" name="body" maxlength="400" required></textarea></label>
      <label class="field"><span class="label">Opens <span class="faint">(optional)</span></span><input class="input" name="url" placeholder="/tournaments"></label>
      <button class="btn primary block" style="margin-top:12px">${ic('send')} Send to players</button></form>`);
  body.querySelectorAll('[data-sw]').forEach((i) => (i.onchange = async () => {
    try { await post('/admin/settings', { [i.dataset.sw]: i.checked }); toast('Saved'); } catch (e) { i.checked = !i.checked; toast(e.message, 'err'); }
  }));
  body.querySelector('#notice').onsubmit = (e) => { e.preventDefault(); busy(e.target.querySelector('button'), async () => { await post('/admin/settings', { notice: new FormData(e.target).get('notice') }); toast('Notice saved'); }); };
  body.querySelector('#bc').onsubmit = async (e) => {
    e.preventDefault();
    const d = new FormData(e.target);
    if (!(await confirmSheet({ title: 'Send to players?', message: `"${d.get('title')}" goes to ${d.get('country') ? (d.get('country') === 'NG' ? 'everyone in Nigeria' : 'everyone in Ghana') : 'every player'}.`, confirm: 'Send' }))) return;
    busy(e.target.querySelector('button.primary'), async () => {
      const { sent } = await post('/admin/broadcast', { country: d.get('country'), title: d.get('title'), body: d.get('body'), url: d.get('url') });
      toast(`Sending to ${sent} players`); e.target.reset();
    });
  };
}

// ── Cup controls ───────────────────────────────────────────────────
async function manageCup(t, redraw) {
  const { standings } = await get('/tournaments/' + t.id);
  const players = standings || [];
  const own = !t.hostId && t.fixedPrizes;
  sheet(String(html`${sheetHead(t.name, `${t.status === 'open' ? 'Registering' : 'In progress'} · ${t.playerCount}/${t.maxPlayers} players`)}
    ${t.status === 'open' && t.format !== 'ffa' ? html`<button class="btn primary block" id="mc-start">${ic('zap')} Start now with ${t.playerCount} players</button>
      <p class="hint">The cup size becomes ${t.playerCount}. Players are drawn now.</p>` : ''}
    ${own ? html`<form id="mc-prizes" class="card flat" style="margin-top:12px"><div class="h3">Prizes</div>
      <div class="grid-2" style="margin-top:8px"><label class="field" style="margin-top:0"><span class="label">₵ (1st, 2nd, …)</span><input class="input" name="ghs" value="${(t.fixedPrizes.GHS || []).map((x) => x / 100).join(', ')}"></label>
      <label class="field" style="margin-top:0"><span class="label">₦ (1st, 2nd, …)</span><input class="input" name="ngn" value="${(t.fixedPrizes.NGN || []).map((x) => x / 100).join(', ')}"></label></div>
      <button class="btn secondary block" style="margin-top:10px">Save prizes</button></form>` : ''}
    <button class="btn secondary block" id="mc-roster" style="margin-top:16px">${ic('users')} Players, check-in &amp; waitlist (${players.length})</button>
    <p class="hint">See when each player was last online, and replace or remove them. Change the date with Edit on the cup page.</p>`), {
    label: 'Manage cup',
    onMount(root, close) {
      root.querySelector('#mc-start')?.addEventListener('click', async (e) => {
        if (await confirmSheet({ title: 'Start the cup now?', message: `It starts with the ${t.playerCount} players who joined. Nobody else can join.`, confirm: 'Start now' }))
          busy(e.target, async () => { await post(`/admin/tournaments/${t.id}/start`); close(); toast('Cup started'); redraw(); });
      });
      const pf = root.querySelector('#mc-prizes');
      if (pf) pf.onsubmit = (e) => {
        e.preventDefault();
        const list = (v) => v.split(',').map((x) => Math.round(parseFloat(x) * 100)).filter((x) => x > 0);
        busy(pf.querySelector('button'), async () => { await post(`/admin/tournaments/${t.id}/prizes`, { GHS: list(pf.ghs.value), NGN: list(pf.ngn.value) }); toast('Prizes saved'); redraw(); });
      };
      root.querySelector('#mc-roster').onclick = async () => { close(); const { rosterSheet } = await import('./tournament.js'); rosterSheet(t, redraw); };
    },
  });
}

// ── Clips review ───────────────────────────────────────────────────
let clipStatus = 'pending';
async function clipsTab(body, redraw) {
  const { clips, reward } = await get('/admin/clips?status=' + clipStatus);
  body.innerHTML = String(html`<div class="chips" style="margin-bottom:12px">${[['pending', 'Waiting'], ['approved', 'In the feed']].map(([k, l]) => html`<button class="chip ${k === clipStatus ? 'active' : ''}" data-cs="${k}">${l}</button>`)}</div>
    <p class="small muted" style="margin-bottom:12px">Reward pays ${money(reward.NGN, 'NGN')} / ${money(reward.GHS, 'GHS')} (max 3 per player a week). The most-liked clip each week is paid automatically on Monday.</p>
    ${clips.length ? html`<div class="stack">${clips.map((c) => html`<div class="card" data-item="${c.id}">
      <div class="clip-media" data-aplay="${c.id}">${c.hasPoster ? html`<img data-apost="${c.id}" alt="">` : html`<img class="clip-gameart" src="/games/${c.game}.webp" alt="">`}<span class="clip-play">${ic('chevronRight')}</span><span class="clip-len">0:${String(c.seconds).padStart(2, '0')}</span></div>
      <div class="h3" style="margin-top:10px">${c.title}</div>
      <div class="small muted"><a href="/admin/users/${c.userId}">${c.username}</a> · ${gameName(c.game)} · ${timeAgo(c.createdAt)} · ${c.likes} likes${c.rewarded ? ` · rewarded ${money(c.rewarded, c.currency)}` : ''}</div>
      <div class="grid-2" style="margin-top:12px">${c.status === 'pending'
        ? html`<button class="btn danger sm" data-cr="${c.id}">Reject</button><button class="btn primary sm" data-ca="${c.id}">Approve</button>`
        : html`<button class="btn secondary sm" data-cf="${c.id}" data-on="${c.featured ? '' : 1}">${c.featured ? 'Unfeature' : 'Feature'}</button>
          <button class="btn primary sm" data-cw="${c.id}" ${c.rewarded ? 'disabled' : ''}>${ic('trophy')} ${c.rewarded ? 'Rewarded' : 'Reward'}</button>`}</div>
    </div>`)}</div>` : html`<div class="card flat">${empty('tv', 'Nothing here', clipStatus === 'pending' ? 'New clips to review appear here.' : 'Approved clips appear here.')}</div>`}`);
  body.querySelectorAll('[data-cs]').forEach((b) => (b.onclick = () => { clipStatus = b.dataset.cs; redraw(); }));
  body.querySelectorAll('[data-apost]').forEach(async (img) => {
    const res = await api('GET', `/clips/${img.dataset.apost}/poster`, undefined, { raw: true, quiet: true }).catch(() => null);
    if (res?.ok) img.src = URL.createObjectURL(await res.blob());
  });
  body.querySelectorAll('[data-aplay]').forEach((m) => (m.onclick = async () => {
    if (m.querySelector('video')) return;
    const res = await api('GET', `/clips/${m.dataset.aplay}/video`, undefined, { raw: true }).catch(() => null);
    if (!res?.ok) return toast("Couldn't load the clip", 'err');
    m.innerHTML = `<video src="${URL.createObjectURL(await res.blob())}" controls autoplay playsinline></video>`;
  }));
  const review = (id, action, reason) => post(`/admin/clips/${id}/review`, { action, reason });
  body.querySelectorAll('[data-ca]').forEach((b) => (b.onclick = () => busy(b, async () => { await review(b.dataset.ca, 'approve'); toast('Approved'); redraw(); })));
  body.querySelectorAll('[data-cf]').forEach((b) => (b.onclick = () => busy(b, async () => { await review(b.dataset.cf, b.dataset.on ? 'feature' : 'unfeature'); redraw(); })));
  body.querySelectorAll('[data-cw]').forEach((b) => (b.onclick = async () => {
    if (await confirmSheet({ title: 'Reward this clip?', message: `Pays ${money(reward.NGN, 'NGN')} / ${money(reward.GHS, 'GHS')} to the player's wallet.`, confirm: 'Reward' }))
      busy(b, async () => { await post(`/admin/clips/${b.dataset.cw}/reward`); toast('Rewarded'); redraw(); });
  }));
  body.querySelectorAll('[data-cr]').forEach((b) => (b.onclick = () => {
    sheet(String(html`${sheetHead('Reject clip', 'The player sees the reason')}<form id="crf"><label class="field"><span class="label">Reason</span><input class="input" name="reason" maxlength="200" required placeholder="e.g. Not your own gameplay"></label>
      <div class="sheet-actions"><button class="btn danger block">Reject</button></div></form>`), {
      label: 'Reject clip',
      onMount(root, close) { root.querySelector('#crf').onsubmit = (e) => { e.preventDefault(); busy(e.target.querySelector('button'), async () => { await review(b.dataset.cr, 'reject', new FormData(e.target).get('reason')); close(); redraw(); }); }; },
    });
  }));
}
