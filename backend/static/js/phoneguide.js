// "Make notifications reliable": many Android phones (Honor, Huawei, Tecno,
// Infinix, Xiaomi, Samsung…) put the browser to sleep to save battery, so
// notifications arrive late or not at all. This sheet shows the exact switches
// for the player's phone and sends a test notification.
import { post } from './api.js';
import { html, ic, sheet, sheetHead, toast } from './ui.js';
import { isIOS, syncPushSubscription, pushState } from './pwa.js';
import { inApp, nativeInfo, appRequestBattery, appNotificationSettings, appRelease, appDownloadSheet } from './native.js';

// Inside the Android app the steps are about the CrestArena app, not Chrome.
const forApp = (s) => s.replace(/Chrome\/CrestArena/g, 'CrestArena').replace(/ \(and <b>CrestArena<\/b> if you installed the app\)/g, '').replace(/Chrome/g, 'CrestArena');

const BRANDS = [
  ['honor', 'Honor / Huawei', [
    'Open <b>Settings → Battery → App launch</b>.',
    'Find <b>Chrome</b> (and <b>CrestArena</b> if you installed the app). Turn <b>off</b> "Manage automatically".',
    'In the box that opens, switch <b>on</b> all three: Auto-launch, Secondary launch, Run in background. Tap OK.',
    'Open <b>Settings → Apps → Apps → Chrome → Notifications</b>. Allow notifications, then tap the CrestArena channel and turn on <b>Banners</b>, <b>Lock screen</b> and <b>Sound</b>.',
    'Open recent apps, swipe <b>down</b> on Chrome/CrestArena to <b>lock</b> it (a padlock appears), so cleaning recent apps doesn\'t close it.',
  ]],
  ['tecno', 'Tecno / Infinix / itel', [
    'Open <b>Settings → Battery → App battery management</b> (or Phone Master → Power saving).',
    'Find <b>Chrome</b> and choose <b>No restrictions</b> / allow running in the background.',
    'Open <b>Settings → Apps → Auto-start</b> (or App management → Auto-start) and switch <b>Chrome on</b>.',
    'Open <b>Settings → Notifications → Chrome</b> and allow <b>Lock screen</b>, <b>Banners / Floating</b> and <b>Sound</b>.',
    'In recent apps, lock Chrome/CrestArena so cleaning doesn\'t close it.',
  ]],
  ['xiaomi', 'Xiaomi / Redmi / POCO', [
    'Open <b>Settings → Apps → Manage apps → Chrome</b>.',
    'Turn <b>Autostart on</b>.',
    'Tap <b>Battery saver</b> and choose <b>No restrictions</b>.',
    'Tap <b>Notifications</b>: allow notifications, <b>Floating</b>, <b>Lock screen</b> and <b>Sound</b>.',
    'In recent apps, long-press Chrome/CrestArena and tap the <b>lock</b>.',
  ]],
  ['samsung', 'Samsung', [
    'Open <b>Settings → Apps → Chrome → Battery</b> and choose <b>Unrestricted</b>.',
    'Open <b>Settings → Battery → Background usage limits</b>. Make sure Chrome is not in "Sleeping apps"; add it to <b>Never sleeping apps</b>.',
    'Open <b>Settings → Notifications → App notifications → Chrome</b>, allow it, and set CrestArena to <b>Alert</b> with pop-up.',
  ]],
  ['oppo', 'Oppo / Realme / Vivo', [
    'Open <b>Settings → Battery</b> (More settings → App battery management).',
    'Find <b>Chrome</b>: allow <b>background activity</b> and <b>auto launch</b>.',
    'Open <b>Settings → Notifications → Chrome</b>: allow banners, lock screen and sound.',
    'In recent apps, lock Chrome/CrestArena.',
  ]],
  ['iphone', 'iPhone', [
    'In Safari tap <b>Share → Add to Home Screen</b>, then open CrestArena from the Home Screen icon.',
    'Turn on match alerts in Profile, and tap <b>Allow</b>.',
    'Open <b>Settings → Notifications → CrestArena</b>: allow, turn on Lock Screen and Banners, set banner style to <b>Persistent</b>.',
    'If you use Focus / Do Not Disturb, add CrestArena to the allowed apps.',
  ]],
];

function guessBrand() {
  const ua = navigator.userAgent;
  if (isIOS) return 'iphone';
  if (/HONOR|HUAWEI/i.test(ua)) return 'honor';
  if (/TECNO|Infinix|itel/i.test(ua)) return 'tecno';
  if (/Redmi|POCO|Xiaomi|\bMi /i.test(ua)) return 'xiaomi';
  if (/SM-|Samsung/i.test(ua)) return 'samsung';
  if (/OPPO|CPH\d|RMX\d|vivo|realme/i.test(ua)) return 'oppo';
  return 'honor';
}

const seenKey = 'crestarena.phoneguide.v1';
export const guideSeen = () => { try { return !!localStorage.getItem(seenKey); } catch { return true; } };

export function phoneGuide() {
  let brand = guessBrand();
  try { localStorage.setItem(seenKey, '1'); } catch { /* private mode */ }
  const steps = () => BRANDS.find((b) => b[0] === brand)[2].map((s) => (inApp ? forApp(s) : s));
  const info = inApp ? nativeInfo() : {};
  sheet(String(html`${sheetHead('Make notifications reliable', "Phones put apps to sleep to save battery. Do this once so you never miss a message or match.")}
    ${inApp ? html`<div class="card flat" style="margin-bottom:12px">
        <div class="h3 row" style="gap:8px">${ic('phone')} CrestArena app</div>
        <div class="grid-2" style="margin-top:10px">
          <button class="btn ${info.battery ? 'secondary' : 'primary'} sm" type="button" id="pg-batt">${info.battery ? ic('check') : ''} ${info.battery ? 'Runs in background' : 'Allow background'}</button>
          <button class="btn secondary sm" type="button" id="pg-notif">Notification settings</button></div>
        <p class="tiny faint" style="margin-top:8px">${info.push === 'fcm' ? 'Alerts come through Google’s delivery service, even when the app is closed.' : 'This phone has no Google services, so CrestArena keeps its own connection open (you’ll see a small "alerts are on" notice).'}</p></div>`
      : html`<div id="pg-app"></div>`}
    <div class="chips" id="pg-brands">${BRANDS.map(([id, name]) => html`<button class="chip ${id === brand ? 'active' : ''}" type="button" data-brand="${id}">${name}</button>`)}</div>
    <ol class="guide-steps" id="pg-steps"></ol>
    <p class="tiny faint">Menu names can differ slightly between phone models. If the phone is switched off, notifications arrive as soon as it's back on.</p>
    <div class="sheet-actions"><button class="btn primary block" id="pg-test">${ic('bellRing')} Send a test notification</button>
      <p class="hint center">Tap it, lock your phone, and the test arrives in about 10 seconds.</p></div>`), {
    label: 'Make notifications reliable',
    onMount(root) {
      const drawSteps = () => { root.querySelector('#pg-steps').innerHTML = steps().map((s) => `<li>${s}</li>`).join(''); };
      root.querySelector('#pg-batt')?.addEventListener('click', () => appRequestBattery());
      root.querySelector('#pg-notif')?.addEventListener('click', () => appNotificationSettings());
      // Android browsers: offer the app (once it's published).
      appRelease().then((rel) => {
        const slot = root.querySelector('#pg-app');
        if (!rel || !slot) return;
        slot.innerHTML = String(html`<div class="notice brand" style="margin-bottom:12px">${ic('bellRing')}<div class="small"><b>Loudest alerts: get the CrestArena app.</b> Our own sound, even when it's closed. <button class="link" type="button" id="pg-get">Get it</button></div></div>`);
        slot.querySelector('#pg-get').onclick = () => appDownloadSheet(rel);
      });
      drawSteps();
      root.querySelectorAll('[data-brand]').forEach((b) => (b.onclick = () => {
        brand = b.dataset.brand;
        root.querySelectorAll('[data-brand]').forEach((x) => x.classList.toggle('active', x === b));
        drawSteps();
      }));
      root.querySelector('#pg-test').onclick = async (e) => {
        if (pushState() !== 'granted') return toast('Turn on match alerts in Profile first.', 'info');
        const btn = e.currentTarget; btn.disabled = true;
        setTimeout(() => { btn.disabled = false; }, 15000);
        try {
          await syncPushSubscription(); // make sure this phone is signed up with the current key
          const { devices } = await post('/notifications/test');
          if (!devices) return toast("This phone isn't signed up for notifications. Turn match alerts off and on again in Profile.", 'err');
          toast(`Sent to ${devices} device${devices > 1 ? 's' : ''}. Lock your phone now: it arrives in about 10 seconds.`);
          const onResult = (ev) => {
            document.removeEventListener('push_test', onResult);
            const r = ev.detail || {};
            if (r.delivered > 0) toast(`Delivered ✓ (${r.delivered} of ${r.devices}). If nothing popped up, the phone's battery settings above are blocking it.`);
            else toast("It didn't go through: " + ((r.errors || [])[0] || 'unknown problem') + '. Turn match alerts off and on again in Profile.', 'err');
          };
          document.addEventListener('push_test', onResult);
          setTimeout(() => document.removeEventListener('push_test', onResult), 30000);
        } catch (err) { toast(err.message, 'err'); }
      };
    },
  });
}
