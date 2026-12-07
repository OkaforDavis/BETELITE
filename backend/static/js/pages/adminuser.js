// Admin: one player's full page, with actions (restrict, sign out, edit,
// membership, message, notes). Sections show only for the admin's powers.
import { get, post } from '../api.js';
import { store, can, gameName } from '../store.js';
import { html, ic, avatar, money, timeAgo, empty, sheet, sheetHead, busy, toast, confirmSheet, statusBadge, scoreLine } from '../ui.js';

const when = (d) => (d ? new Date(d).toLocaleString(undefined, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : '—');

export default async function adminUser(view, { id }) {
  if (!store.get().profile?.isAdmin) { view.innerHTML = String(html`<div class="page">${empty('lock', 'Admins only', '')}</div>`); return; }
  async function load() {
    let p;
    try { const res = await get('/admin/users/' + encodeURIComponent(id)); p = res.player; p.watching = res.watching; } catch (e) {
      view.innerHTML = String(html`<div class="page"><a href="/admin?tab=users" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Admin</a>${empty('alert', "Couldn't load this player", e.message)}</div>`); return;
    }
    draw(p);
  }

  function draw(p) {
    const r = p.restriction;
    const blocked = r && (r.banned || (r.suspendedUntil && new Date(r.suspendedUntil) > new Date()));
    const muted = r && r.mutedUntil && new Date(r.mutedUntil) > new Date();
    view.innerHTML = String(html`<div class="page">
      <a href="/admin?tab=users" class="row small muted" style="gap:4px;margin-bottom:12px">${ic('chevronLeft')}Admin</a>
      <div class="card pad-lg">
        <div class="row" style="gap:14px;align-items:center">${avatar(p.username, p.avatarUrl, 'lg')}
          <div class="grow" style="min-width:0"><div class="row between" style="gap:8px"><div class="h1 ellipsis">${p.username || 'Player'}</div>
            <button class="icon-btn star-btn ${p.watching ? 'on' : ''}" id="watch" aria-label="Alert me when online" title="Alert me when this player comes online">${ic('star')}</button></div>
            <div class="small muted ellipsis">${p.email}</div>
            <div class="row" style="gap:6px;margin-top:6px;flex-wrap:wrap">
              ${p.online ? html`<span class="badge brand"><i class="live-dot on"></i>Online now</span>` : html`<span class="badge">Last seen ${p.lastSeenAt ? timeAgo(p.lastSeenAt) : 'unknown'}</span>`}
              <span class="badge">${p.country || '—'} · ${p.currency}</span>
              ${p.membership ? html`<span class="badge tier-pro">${ic('sparkles')}${p.membership.tier}</span>` : ''}
              ${p.adminPerms?.length ? html`<span class="badge warn">${ic('shield')}Admin</span>` : ''}
              ${blocked ? html`<span class="badge danger">${r.banned ? 'Banned' : 'Suspended'}</span>` : ''}${muted ? html`<span class="badge danger">Muted</span>` : ''}
            </div></div></div>
        ${blocked || muted ? html`<div class="notice danger" style="margin-top:14px">${ic('alert')}<div class="small">${r.banned ? 'Banned' : r.suspendedUntil && new Date(r.suspendedUntil) > new Date() ? 'Suspended until ' + when(r.suspendedUntil) : ''}${muted ? ` Muted until ${when(r.mutedUntil)}.` : ''}${r.reason ? ` Reason: ${r.reason}` : ''}</div></div>` : ''}
        <div class="grid-3" style="margin-top:16px">
          <div class="stat"><div class="v num">${p.stats.played}</div><div class="k">Matches</div></div>
          <div class="stat"><div class="v num">${p.stats.played ? Math.round((p.stats.won / p.stats.played) * 100) : 0}%</div><div class="k">Win rate</div></div>
          <div class="stat"><div class="v num ${p.stats.disputes > 2 ? 'danger-text' : ''}">${p.stats.disputes}</div><div class="k">Disputes</div></div>
        </div>
        ${p.balance != null ? html`<div class="row between" style="margin-top:12px"><span class="muted small">Wallet</span><b class="num">${money(p.balance, p.currency)}</b></div>` : ''}
        <div class="small faint" style="margin-top:8px">Joined ${when(p.createdAt)} · ${p.referralCount} referrals · ${p.tickets} complaints · <span class="num break-all">${p.id}</span></div>
      </div>

      <section class="section"><div class="section-head"><h2 class="h2">Actions</h2></div>
        <div class="admin-actions">
          ${can('support') ? html`<button class="btn secondary" data-act="message">${ic('send')} Message</button>` : ''}
          <button class="btn secondary" data-act="edit">${ic('edit')} Edit</button>
          ${can('money') ? html`<button class="btn secondary" data-act="membership">${ic('sparkles')} Give membership</button>` : ''}
          <button class="btn secondary" data-act="verify">${ic('checkCircle')} Verify email</button>
          ${muted ? html`<button class="btn secondary" data-act="unmute">Unmute</button>` : html`<button class="btn secondary" data-act="mute">${ic('chat')} Mute</button>`}
          ${blocked ? html`<button class="btn primary" data-act="${r.banned ? 'unban' : 'unsuspend'}">Restore account</button>`
            : html`<button class="btn danger" data-act="suspend">Suspend</button><button class="btn danger" data-act="ban">Ban</button>`}
          <button class="btn ghost" data-act="signout">${ic('logout')} Sign out everywhere</button>
        </div>
        <p class="hint">Email verification is automatic. Use "Verify email" only if a player can't get the email.</p>
      </section>

      <section class="section"><div class="section-head"><h2 class="h2">Game IDs</h2></div>
        <div class="list">${p.games?.length ? p.games.map((g) => html`<div class="list-row"><div class="grow"><div class="h3">${gameName(g.game)}</div><div class="small muted">${g.gamertag}${g.ingameId ? ' · ID ' + g.ingameId : ''}</div></div>
          <span class="badge ${g.locked ? '' : 'brand'}">${g.locked ? 'Locked' : 'Editable'}</span></div>`) : html`<div class="list-row muted small">No game IDs</div>`}</div></section>

      <section class="section"><div class="section-head"><h2 class="h2">Recent matches</h2></div>
        <div class="list">${p.matches?.length ? p.matches.map((m) => html`<a class="list-row" href="/match/${m.id}" style="color:inherit">
          <div class="grow" style="min-width:0"><div class="small ellipsis">${m.homeName} vs ${m.awayName || 'bye'}</div><div class="tiny faint">${gameName(m.game)} · ${m.kind === 'p2p' ? '1v1' : m.tournamentName} · ${timeAgo(m.createdAt)}</div></div>
          <div style="text-align:right">${scoreLine(m)}<div style="margin-top:4px">${statusBadge(m.status)}</div></div></a>`) : html`<div class="list-row muted small">No matches</div>`}</div></section>

      ${p.cups?.length ? html`<section class="section"><div class="section-head"><h2 class="h2">Cups</h2></div>
        <div class="list">${p.cups.map((c) => html`<a class="list-row" href="/tournaments/${c.id}" style="color:inherit"><div class="grow">${c.name}</div><span class="small muted">${c.position ? '#' + c.position : c.status}</span></a>`)}</div></section>` : ''}

      ${p.transactions ? html`<section class="section"><div class="section-head"><h2 class="h2">Transactions</h2></div>
        <div class="list">${p.transactions.length ? p.transactions.map((t) => html`<div class="list-row"><div class="grow"><div class="small">${t.type.replace(/_/g, ' ')}</div><div class="tiny faint">${when(t.createdAt)}</div></div>
          <b class="num ${t.amount > 0 ? 'brand-text' : ''}">${t.amount > 0 ? '+' : ''}${money(t.amount, p.currency)}</b></div>`) : html`<div class="list-row muted small">None</div>`}</div></section>` : ''}

      ${p.withdrawals ? html`<section class="section"><div class="section-head"><h2 class="h2">Withdrawals</h2></div>
        <div class="list">${p.withdrawals.length ? p.withdrawals.map((w) => html`<div class="list-row"><div class="grow"><div class="small">${when(w.createdAt)}</div></div><span class="badge">${w.status}</span><b class="num" style="margin-left:10px">${money(w.amount, w.currency)}</b></div>`) : html`<div class="list-row muted small">None</div>`}</div></section>` : ''}

      <section class="section"><div class="section-head"><h2 class="h2">Admin notes</h2></div>
        <form id="note" class="row" style="gap:8px"><input class="input grow" name="body" maxlength="1000" placeholder="Private note (only admins see it)" required><button class="btn secondary">${ic('plus')}</button></form>
        <div class="list" style="margin-top:10px">${p.notes.length ? p.notes.map((n) => html`<div class="list-row" style="align-items:flex-start"><div class="grow"><div class="small" style="white-space:pre-wrap">${n.body}</div><div class="tiny faint">${n.author} · ${timeAgo(n.createdAt)}</div></div></div>`) : html`<div class="list-row muted small">No notes yet</div>`}</div>
      </section>
    </div>`);

    view.querySelector('#watch').onclick = async (e) => {
      const b = e.currentTarget; const on = !p.watching;
      try { await post(`/admin/users/${encodeURIComponent(id)}/watch`, { on }); p.watching = on; b.classList.toggle('on', on); toast(on ? "Starred. You'll get a phone alert when they come online." : 'Removed from your watch list'); }
      catch (err) { toast(err.message, 'err'); }
    };
    view.querySelector('#note').onsubmit = (e) => {
      e.preventDefault();
      busy(e.target.querySelector('button'), async () => { await post(`/admin/users/${id}/notes`, { body: new FormData(e.target).get('body') }); toast('Note saved'); load(); });
    };
    view.querySelectorAll('[data-act]').forEach((b) => (b.onclick = () => act(b.dataset.act, p, b)));
  }

  function formSheet(title, sub, fields, submit, onSubmit) {
    sheet(String(html`${sheetHead(title, sub)}<form id="af">${fields}<div class="sheet-actions"><button class="btn primary block" type="submit">${submit}</button></div></form>`), {
      label: title,
      onMount(root, close) {
        const f = root.querySelector('#af');
        f.onsubmit = (e) => { e.preventDefault(); busy(f.querySelector('[type=submit]'), async () => { await onSubmit(new FormData(f)); close(); load(); }); };
      },
    });
  }
  const restrict = (body, msg) => async () => { await post(`/admin/users/${id}/restrict`, body); toast(msg); };

  async function act(a, p, btn) {
    const reasonField = html`<label class="field"><span class="label">Reason <span class="faint">(the player sees it)</span></span><input class="input" name="reason" maxlength="200" required></label>`;
    switch (a) {
      case 'message':
        return formSheet(`Message ${p.username}`, 'They get a notification', html`<label class="field"><span class="label">Title</span><input class="input" name="title" maxlength="80" required></label>
          <label class="field"><span class="label">Message</span><textarea class="textarea" name="body" maxlength="600" required></textarea></label>`, 'Send',
          async (d) => { await post(`/admin/users/${id}/message`, { title: d.get('title'), body: d.get('body') }); toast('Message sent'); });
      case 'edit':
        return formSheet(`Edit ${p.username}`, 'Changes are logged', html`<label class="field"><span class="label">Display name</span><input class="input" name="username" value="${p.username}" minlength="3" maxlength="24" required></label>
          ${(p.games || []).map((g) => html`<div class="field"><span class="label">${gameName(g.game)}</span><input class="input" name="tag:${g.game}" value="${g.gamertag}">
            <label class="check" style="margin-top:6px"><input type="checkbox" name="unlock:${g.game}" ${g.locked ? '' : 'checked'}><span>Let them change it</span></label></div>`)}`, 'Save',
          async (d) => {
            const games = (p.games || []).map((g) => ({ game: g.game, gamertag: d.get('tag:' + g.game) || g.gamertag, unlock: d.get('unlock:' + g.game) === 'on' }));
            await post(`/admin/users/${id}/edit`, { username: d.get('username'), games }); toast('Saved');
          });
      case 'membership':
        return formSheet('Give a membership', 'Free, stacked after any current plan', html`<label class="field"><span class="label">Plan</span><select class="select" name="tier"><option value="pro">Pro</option><option value="pro_plus">Pro Plus</option><option value="elite">Elite</option></select></label>
          <label class="field"><span class="label">Days</span><input class="input num" name="days" type="number" min="1" max="365" value="30" required></label>`, 'Give membership',
          async (d) => { await post(`/admin/users/${id}/membership`, { tier: d.get('tier'), days: +d.get('days') }); toast('Membership given'); });
      case 'verify':
        if (await confirmSheet({ title: 'Mark email as verified?', message: 'Only do this if the player really owns the email and the link isn\'t reaching them.', confirm: 'Verify email' }))
          busy(btn, async () => { await post(`/admin/users/${id}/verify-email`); toast('Email verified'); });
        return;
      case 'mute':
        return formSheet(`Mute ${p.username}`, "They can't send chat messages", html`<label class="field"><span class="label">For</span><select class="select" name="hours"><option value="1">1 hour</option><option value="24" selected>1 day</option><option value="168">7 days</option><option value="720">30 days</option></select></label>${reasonField}`, 'Mute',
          async (d) => restrict({ action: 'mute', amount: +d.get('hours'), reason: d.get('reason') }, 'Muted')());
      case 'suspend':
        return formSheet(`Suspend ${p.username}`, "They can browse and contact support, but can't play or withdraw", html`<label class="field"><span class="label">Days</span><input class="input num" name="days" type="number" min="1" max="365" value="3" required></label>${reasonField}`, 'Suspend',
          async (d) => restrict({ action: 'suspend', amount: +d.get('days'), reason: d.get('reason') }, 'Suspended')());
      case 'ban':
        return formSheet(`Ban ${p.username}`, 'Until you restore them. Their wallet stays as it is.', reasonField, 'Ban player',
          async (d) => restrict({ action: 'ban', reason: d.get('reason') }, 'Banned')());
      case 'unban': case 'unsuspend': case 'unmute':
        return busy(btn, async () => { await restrict({ action: a }, 'Restored')(); load(); });
      case 'signout':
        if (await confirmSheet({ title: 'Sign out everywhere?', message: 'Every device this player is signed in on is signed out now.', confirm: 'Sign out', danger: true }))
          busy(btn, async () => { await post(`/admin/users/${id}/signout`); toast('Signed out'); });
    }
  }
  await load();
}
