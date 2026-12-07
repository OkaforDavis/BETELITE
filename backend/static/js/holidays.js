/*!
 * CrestHolidays v2 · by WebCrest
 * Automatic, interactive holiday themes for WebCrest brands (WebCrest, CrestArena, ErrandSol).
 * It checks the date, dresses the logo, adds a themed bar or header chip with a live countdown,
 * a garland, a hidden-item hunt, tap-to-celebrate on the logo, soft sounds and a pointer trail.
 * After the holiday it switches itself off. No logo files change. No libraries, ~35 KB.
 *
 * Use as a script tag:   <script src="/js/crest-holidays.js" data-brand="webcrest" defer></script>
 * or as a module:        window.CrestHolidaysConfig = { brand: 'crestarena', ... }; import './holidays.js';
 *
 * Options (data-* on the script tag, or keys in window.CrestHolidaysConfig):
 *   brand      webcrest | crestarena | errandsol (auto-detected from the domain if left out)
 *   selector   CSS selector for logo images
 *   bar        top (full bar above the page) | chip (small chip in the header + sheet) | off
 *   host       element the chip/garland attaches to in chip mode, e.g. ".appbar"
 *   country    gh,ng          skip   comma list of themes to never show
 *   effects / hunt / sound / trail / accent / greeting    on | off
 *   soundKey   localStorage key holding 'off' to mute (share the app's own mute)
 *   offKey     localStorage key holding 'off' to turn all holiday effects off (for a settings switch)
 *   huntAvoid  regex of paths where no hidden items appear (default: match, wallet, payments, admin)
 *   ctaText / ctaHref   optional button in the bar
 * Preview: ?holiday=christmas  (newyear, valentine, ghindependence, eid-fitr, easter, eid-adha,
 *   ngindependence, blackfriday) · ?holiday=off · &hdate=2026-12-20 fakes today's date.
 * Events on window: crestholiday:start, crestholiday:found {count,total}, crestholiday:complete.
 * <html> gets class "holiday-<id>" and data-holiday="<id>" so a site can add its own CSS.
 */
(function () {
  'use strict';
  if (window.CrestHolidays) return;
  var script = document.currentScript || document.querySelector('script[src*="crest-holidays"]');
  var CFG = window.CrestHolidaysConfig || {};
  var attr = function (n, d) {
    var camel = n.replace(/-(\w)/g, function (m, c) { return c.toUpperCase(); });
    if (CFG[camel] != null && CFG[camel] !== '') return String(CFG[camel]);
    var v = script && script.getAttribute && script.getAttribute('data-' + n); return v == null || v === '' ? d : v;
  };
  var on = function (n, d) { return attr(n, d) !== 'off'; };
  var store = { get: function (k) { try { return localStorage.getItem(k); } catch (e) { return null; } }, set: function (k, v) { try { localStorage.setItem(k, v); } catch (e) {} } };
  var mq = function (q) { return !!(window.matchMedia && matchMedia(q).matches); };
  var RM = mq('(prefers-reduced-motion: reduce)'), FINE = mq('(hover: hover) and (pointer: fine)'), SMALL = innerWidth < 700;
  var R = Math.random;

  // ───────────────────────── brands ─────────────────────────
  var BRANDS = {
    webcrest: { name: 'WebCrest', selector: 'img.logo, img[src*="logo-nav"], img[src*="logo-icon"], [data-holiday-logo]', bar: 'top',
      spots: [{ match: 'logo-icon', hat: { x: 0.50, y: 0.20, s: 0.36 }, area: [0.1, 0.1, 0.9, 0.9] }, { match: '', hat: { x: 0.215, y: 0.455, s: 0.15 }, area: [0.14, 0.27, 0.86, 0.66] }] },
    crestarena: { name: 'CrestArena', selector: 'img[src*="wordmark.png"], img[src*="/icons/mark.png"], [data-holiday-logo]', bar: 'chip', host: '.appbar',
      huntAvoid: '^/(match|matches|tournaments|wallet|withdraw|deposit|pay|checkout|admin)', soundKey: 'crestarena.sound', offKey: 'crestarena.holidays',
      spots: [{ match: 'wordmark', hat: { x: 0.088, y: 0.14, s: 0.125 }, area: [0, 0, 1, 1] }, { match: 'mark', hat: { x: 0.56, y: 0.16, s: 0.55 }, area: [0.12, 0.1, 0.92, 0.92] }, { match: '', hat: { x: 0.088, y: 0.14, s: 0.125 }, area: [0, 0, 1, 1] }] },
    errandsol: { name: 'ErrandSol', selector: '[data-holiday-logo], img[src*="logo"]', bar: 'top',
      spots: [{ match: '', hat: { x: 0.50, y: 0.36, s: 0.30 }, area: [0.05, 0.05, 0.95, 0.95] }] }
  };
  function detectBrand() {
    var b = attr('brand', ''); if (b) return b.toLowerCase();
    var h = location.hostname;
    if (/crestarena|betelite/.test(h) || document.querySelector('img[src*="wordmark.png"]')) return 'crestarena';
    if (/errandsol/.test(h)) return 'errandsol';
    return 'webcrest';
  }

  // ───────────────────────── dates ─────────────────────────
  function easterSunday(y) { var a = y % 19, b = Math.floor(y / 100), c = y % 100, d = Math.floor(b / 4), e = b % 4, f = Math.floor((b + 8) / 25), g = Math.floor((b - f + 1) / 3), h = (19 * a + b - d - g + 15) % 30, i = Math.floor(c / 4), k = c % 4, l = (32 + 2 * e + 2 * i - h - k) % 7, m = Math.floor((a + 11 * h + 22 * l) / 451), mo = Math.floor((h + l - 7 * m + 114) / 31), da = ((h + l - 7 * m + 114) % 31) + 1; return new Date(y, mo - 1, da); }
  function blackFriday(y) { var d = new Date(y, 10, 1); return new Date(y, 10, 1 + ((4 - d.getDay() + 7) % 7) + 22); }
  var EID_FITR = { 2026: [3, 20], 2027: [3, 10], 2028: [2, 27], 2029: [2, 14], 2030: [2, 4], 2031: [1, 24], 2032: [1, 14] };
  var EID_ADHA = { 2026: [5, 27], 2027: [5, 17], 2028: [5, 5], 2029: [4, 24], 2030: [4, 13], 2031: [4, 2], 2032: [3, 22] };
  var day = function (d) { return new Date(d.getFullYear(), d.getMonth(), d.getDate()); };
  var addDays = function (d, n) { var x = new Date(d); x.setDate(x.getDate() + n); return x; };
  var within = function (d, a, b) { d = day(d); return d >= day(a) && d <= day(b); };
  var md = function (d, m1, d1, m2, d2) { var y = d.getFullYear(); return within(d, new Date(y, m1 - 1, d1), new Date(y, m2 - 1, d2)); };
  var lunarDay = function (tbl, y) { var t = tbl[y]; return t ? new Date(y, t[0] - 1, t[1]) : null; };
  var lunar = function (tbl, d, b, a) { var c = lunarDay(tbl, d.getFullYear()); return !!c && within(d, addDays(c, -b), addDays(c, a)); };
  function now() { var q = /[?&]hdate=(\d{4})-(\d\d)-(\d\d)/.exec(location.search), r = new Date(); return q ? new Date(+q[1], q[2] - 1, +q[3], r.getHours(), r.getMinutes(), r.getSeconds()) : r; }

  // ───────────────────────── art (flat, no glows) ─────────────────────────
  var S = function (vb, body, cls) { return '<svg class="' + (cls || '') + '" viewBox="' + vb + '" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">' + body + '</svg>'; };
  var heartPath = 'M50 86 C 18 62, 2 44, 2 26 C 2 12, 14 2, 28 2 C 38 2, 46 8, 50 16 C 54 8, 62 2, 72 2 C 86 2, 98 12, 98 26 C 98 44, 82 62, 50 86 Z';
  var starPath = 'M40 4 l10.6 23.4 25.4 2.6-19 17.2 5.4 25-22.4-13-22.4 13 5.4-25-19-17.2 25.4-2.6z';
  var ART = {
    santaHat: S('0 0 100 92', '<path d="M14 70 C 20 34, 44 8, 70 10 C 86 11, 96 26, 92 42 C 84 30, 72 26, 62 34 C 70 44, 78 58, 82 70 Z" fill="#D32F2F"/><path d="M14 70 C 20 34, 44 8, 70 10 C 60 14, 40 30, 34 70 Z" fill="#E57373" opacity=".45"/><rect x="6" y="64" width="84" height="18" rx="9" fill="#fff"/><circle cx="92" cy="46" r="9" fill="#fff"/>', 'ch-sway'),
    partyHat: S('0 0 100 100', '<defs><clipPath id="chP"><path d="M18 88 L50 6 L82 88 Z"/></clipPath></defs><path d="M18 88 L50 6 L82 88 Z" fill="#E3A72F"/><g clip-path="url(#chP)" fill="#141414"><rect x="0" y="22" width="100" height="9" transform="rotate(-18 50 50)"/><rect x="0" y="46" width="100" height="9" transform="rotate(-18 50 50)"/><rect x="0" y="70" width="100" height="9" transform="rotate(-18 50 50)"/></g><path d="M14 86 Q50 98 86 86" fill="none" stroke="#ffffff" stroke-width="7" stroke-linecap="round"/><circle cx="50" cy="6" r="7" fill="#ffffff" class="ch-twinkle"/>', 'ch-sway'),
    heart: S('0 0 100 90', '<path d="' + heartPath + '" fill="#E91E63"/><path d="M22 16 C 16 18, 12 24, 12 30" fill="none" stroke="#fff" stroke-opacity=".6" stroke-width="5" stroke-linecap="round"/>', 'ch-beat'),
    eggs: S('0 0 120 80', '<ellipse cx="34" cy="48" rx="20" ry="27" fill="#F8BBD0"/><path d="M15 44 Q34 36 53 44" stroke="#fff" stroke-width="4" fill="none"/><ellipse cx="66" cy="44" rx="22" ry="30" fill="#B3E5FC"/><path d="M45 48 l7 -6 7 6 7 -6 7 6 7 -6 7 6" stroke="#fff" stroke-width="4" fill="none"/><ellipse cx="96" cy="52" rx="17" ry="23" fill="#FFF59D"/><path d="M6 76 Q30 64 60 76 T 114 76" stroke="#7CB342" stroke-width="6" fill="none" stroke-linecap="round"/>', 'ch-bob'),
    bunny: S('0 0 100 90', '<g class="ch-sway"><ellipse cx="34" cy="38" rx="13" ry="36" fill="#fff" stroke="#e7d6dc" stroke-width="3"/><ellipse cx="34" cy="40" rx="6" ry="26" fill="#F8BBD0"/><ellipse cx="68" cy="40" rx="13" ry="36" fill="#fff" stroke="#e7d6dc" stroke-width="3" transform="rotate(14 68 70)"/><ellipse cx="68" cy="42" rx="6" ry="26" fill="#F8BBD0" transform="rotate(14 68 70)"/></g><rect x="14" y="72" width="74" height="12" rx="6" fill="#F48FB1"/>'),
    flagGH: S('0 0 110 100', '<rect x="4" y="4" width="5" height="94" rx="2.5" fill="#6d4c41"/><circle cx="6.5" cy="5" r="5" fill="#E3A72F"/><g class="ch-wave"><path d="M9 8 Q40 0 70 8 T 106 8 V 68 Q 76 60 46 68 T 9 68 Z" fill="#FCD116"/><path d="M9 8 Q40 0 70 8 T 106 8 V 28 Q 76 20 46 28 T 9 28 Z" fill="#CE1126"/><path d="M9 48 Q40 40 70 48 T 106 48 V 68 Q 76 60 46 68 T 9 68 Z" fill="#006B3F"/><path d="M57 27 l3.6 8.5 9.2.6-7 5.9 2.2 8.9-8-4.8-7.9 4.8 2.2-8.9-7.1-5.9 9.2-.6z" fill="#000"/></g>'),
    flagNG: S('0 0 110 100', '<rect x="4" y="4" width="5" height="94" rx="2.5" fill="#6d4c41"/><circle cx="6.5" cy="5" r="5" fill="#E3A72F"/><g class="ch-wave"><path d="M9 8 Q40 0 70 8 T 106 8 V 68 Q 76 60 46 68 T 9 68 Z" fill="#fff" stroke="#dfe6ee" stroke-width="1.5"/><path d="M9 8 Q24 4 38 6 V 66 Q 24 64 9 68 Z" fill="#008751"/><path d="M77 9 Q92 11 106 8 V 68 Q 92 70 77 69 Z" fill="#008751"/></g>'),
    crescent: S('0 0 100 100', '<path d="M58 12 A 38 38 0 1 0 58 88 A 46 46 0 0 1 58 12 Z" fill="#F9C74F"/><path d="M76 34 l3.2 7.6 8.2.6-6.3 5.3 2 8-7.1-4.3-7 4.3 2-8-6.3-5.3 8.2-.6z" fill="#F9C74F" class="ch-twinkle"/>'),
    lantern: S('0 0 60 120', '<g class="ch-swing"><path d="M30 0 V 22" stroke="#B8860B" stroke-width="2.5"/><path d="M18 22 H42 L46 30 H14 Z" fill="#B8860B"/><path d="M14 30 H46 L50 82 H10 Z" fill="#1F5C45"/><path d="M18 34 H42 L45 78 H15 Z" fill="#FFE082" class="ch-flicker"/><path d="M30 34 V78 M22 34 L20 78 M38 34 L40 78" stroke="#1F5C45" stroke-width="2"/><path d="M10 82 H50 L44 92 H16 Z" fill="#B8860B"/><circle cx="30" cy="100" r="4" fill="#B8860B"/></g>'),
    saleTag: S('0 0 100 110', '<g class="ch-swing"><path d="M50 0 V 26" stroke="#9e9e9e" stroke-width="2.5"/><path d="M26 26 H74 L92 46 V100 H8 V46 Z" fill="#E3A72F" stroke="#111" stroke-width="3"/><circle cx="50" cy="40" r="5" fill="#111"/><text x="50" y="74" text-anchor="middle" font-family="Arial Black,Arial,sans-serif" font-weight="900" font-size="20" fill="#111">SALE</text><rect x="20" y="82" width="60" height="7" rx="3.5" fill="#111"/></g>'),
    snowflake: S('0 0 40 40', '<g stroke="#fff" stroke-width="3" stroke-linecap="round"><path d="M20 3 V37 M5 11.5 L35 28.5 M5 28.5 L35 11.5"/><path d="M14 6 L20 11 L26 6 M14 34 L20 29 L26 34"/></g>', 'ch-twinkle'),
    sparkle: function (c) { return S('0 0 40 40', '<path d="M20 0 C 22 14, 26 18, 40 20 C 26 22, 22 26, 20 40 C 18 26, 14 22, 0 20 C 14 18, 18 14, 20 0 Z" fill="' + c + '"/>', 'ch-twinkle'); },
    gift: function (a, b) { return S('0 0 80 84', '<rect x="8" y="30" width="64" height="50" rx="5" fill="' + a + '"/><rect x="4" y="20" width="72" height="16" rx="4" fill="' + a + '"/><rect x="4" y="30" width="72" height="5" fill="#000" opacity=".15"/><rect x="34" y="20" width="12" height="60" fill="' + b + '"/><path d="M40 20 C 26 2, 12 10, 22 20 Z M40 20 C 54 2, 68 10, 58 20 Z" fill="' + b + '"/>'); },
    ornament: function (a) { return S('0 0 70 84', '<rect x="27" y="4" width="16" height="12" rx="3" fill="#C9A227"/><circle cx="35" cy="48" r="32" fill="' + a + '"/><path d="M6 44 Q35 56 64 44" stroke="#fff" stroke-opacity=".7" stroke-width="5" fill="none"/><circle cx="24" cy="36" r="6" fill="#fff" opacity=".55"/>'); },
    egg: function (a, b) { return S('0 0 64 80', '<ellipse cx="32" cy="44" rx="28" ry="34" fill="' + a + '"/><path d="M6 40 l9 -7 9 7 9 -7 9 7 9 -7 8 6" stroke="' + b + '" stroke-width="5" fill="none"/><circle cx="22" cy="58" r="4" fill="' + b + '"/><circle cx="40" cy="62" r="4" fill="' + b + '"/>'); },
    star: function (a) { return S('0 0 80 80', '<path d="' + starPath + '" fill="' + a + '" stroke="#fff" stroke-opacity=".7" stroke-width="3"/>'); },
    lights: function (n) { var cols = ['#E53935', '#FDD835', '#43A047', '#1E88E5', '#FB8C00'], b = '', w = 400, dip = 22; b += '<path d="M0 6 Q ' + w / 4 + ' ' + (6 + dip) + ' ' + w / 2 + ' 6 T ' + w + ' 6" fill="none" stroke="#2e3b2e" stroke-width="2.4"/>'; for (var i = 0; i < n; i++) { var t = (i + 0.5) / n, x = t * w, seg = (t * 2) % 1, y = 6 + dip * 4 * seg * (1 - seg) * 0.98; b += '<g class="ch-bulb" style="animation-delay:' + (i % 3) * 0.45 + 's"><rect x="' + (x - 3) + '" y="' + (y - 1) + '" width="6" height="6" rx="1.5" fill="#2e3b2e"/><ellipse cx="' + x + '" cy="' + (y + 12) + '" rx="6" ry="9" fill="' + cols[i % cols.length] + '"/></g>'; } return S('0 0 400 44', b, ''); }
  };
  // garland along a sagging wire (lights, bunting, hearts, lanterns, stars, eggs)
  function garland(kind, cols, width, h) {
    var step = 44, n = Math.max(8, Math.round(width / step)), W = n * step, b = '', sag = 3;
    var yAt = function (x) { var s = (x / W * sag) % 1; return 2 + 9 * 4 * s * (1 - s); };
    var p = 'M0 2'; for (var k = 1; k <= sag; k++) p += ' Q ' + (W * (k - 0.5) / sag) + ' 20 ' + (W * k / sag) + ' 2';
    b += '<path d="' + p + '" fill="none" stroke="#1d1a17" stroke-opacity=".75" stroke-width="1.5"/>';
    for (var i = 0; i < n; i++) {
      var x = (i + 0.5) * step, y = yAt(x), c = cols[i % cols.length], d = ' style="animation-delay:' + ((i % 4) * 0.35) + 's"';
      if (kind === 'lights') b += '<g class="ch-bulb"' + d + '><rect x="' + (x - 3) + '" y="' + y + '" width="6" height="5" rx="1" fill="#333"/><ellipse cx="' + x + '" cy="' + (y + 13) + '" rx="5.5" ry="8.5" fill="' + c + '"/><ellipse cx="' + (x - 1.8) + '" cy="' + (y + 10) + '" rx="1.6" ry="2.6" fill="#fff" opacity=".55"/></g>';
      else if (kind === 'bunting') b += '<path class="ch-flutter"' + d + ' d="M' + (x - 13) + ' ' + y + ' L' + (x + 13) + ' ' + y + ' L' + x + ' ' + (y + 24) + ' Z" fill="' + c + '"/>';
      else if (kind === 'hearts') b += '<g transform="translate(' + (x - 8) + ' ' + (y + 2) + ') scale(.16)"><path class="ch-beat"' + d + ' d="' + heartPath + '" fill="' + c + '"/></g>';
      else if (kind === 'lanterns') b += '<g class="ch-flicker"' + d + '><path d="M' + x + ' ' + y + ' v6" stroke="#B8860B" stroke-width="1.5"/><rect x="' + (x - 6) + '" y="' + (y + 6) + '" width="12" height="16" rx="3" fill="' + c + '"/><rect x="' + (x - 3.5) + '" y="' + (y + 9) + '" width="7" height="10" rx="2" fill="#FFE082"/></g>';
      else if (kind === 'stars') b += '<g transform="translate(' + (x - 8) + ' ' + (y + 2) + ') scale(.2)"><path class="ch-twinkle"' + d + ' d="' + starPath + '" fill="' + c + '"/></g>';
      else if (kind === 'eggs') b += '<ellipse class="ch-bob"' + d + ' cx="' + x + '" cy="' + (y + 13) + '" rx="7" ry="9" fill="' + c + '"/>';
    }
    return '<svg viewBox="0 0 ' + W + ' 40" preserveAspectRatio="xMidYMin slice" width="100%" height="' + (h || 34) + '" aria-hidden="true">' + b + '</svg>';
  }

  // ───────────────────────── themes ─────────────────────────
  var THEMES = [
    { id: 'christmas', name: 'Christmas', emoji: '🎄', test: function (d) { return md(d, 12, 1, 12, 26); }, target: function (d) { return new Date(d.getFullYear(), 11, 25); },
      bar: '#14532d', stripe: ['#b91c1c', '#ffffff'], ink: '#ffffff', accent: '#E53935', accent2: '#16A34A', garland: 'lights', gcols: ['#F44336', '#FFEB3B', '#4CAF50', '#2196F3', '#FF9800'],
      countdown: 'Christmas in', onday: 'Merry Christmas!', after: 'Merry Christmas & happy holidays!', hunt: 'gifts', huntIcon: function (i) { return i % 2 ? ART.gift('#C62828', '#FFD54F') : ART.ornament(['#1565C0', '#C62828', '#2E7D32', '#F9A825'][i % 4]); },
      deco: [{ art: 'santaHat', at: 'hat' }, { art: 'lights', at: 'under' }, { art: 'snowflake', at: 'box', x: 0.98, y: 0.05, s: 0.07 }], fx: 'snow', burst: ['#ffffff', '#E53935', '#FFD54F', '#43A047'], sound: 'bells', trail: 'snow',
      greet: 'Merry Christmas from {brand}! 5 gifts are hidden around the site 🎁' },
    { id: 'newyear', name: 'New Year', emoji: '🎆', test: function (d) { return md(d, 12, 30, 12, 31) || md(d, 1, 1, 1, 3); }, target: function (d) { return d.getMonth() === 11 ? new Date(d.getFullYear() + 1, 0, 1) : new Date(d.getFullYear(), 0, 1); },
      bar: '#111111', stripe: ['#E3A72F', '#111111'], ink: '#ffffff', accent: '#E3A72F', accent2: '#ffffff', garland: 'stars', gcols: ['#E3A72F', '#ffffff', '#FFD54F'],
      countdown: 'Countdown to {year}', onday: 'Happy New Year {year}!', hunt: 'stars', huntIcon: function () { return ART.star('#E3A72F'); },
      deco: [{ art: 'partyHat', at: 'hat', k: 0.85 }, { art: 'sparkle:#E3A72F', at: 'box', x: 0.97, y: 0.08, s: 0.06 }, { art: 'sparkle:#FFFFFF', at: 'box', x: 0.35, y: 0.98, s: 0.045, delay: 1.1 }], fx: 'fireworks', burst: ['#E3A72F', '#FFD54F', '#ffffff', '#FF4D1A', '#4FC3F7'], sound: 'pop', trail: 'gold',
      greet: 'Happy New Year from {brand}! Catch 5 hidden stars ✨' },
    { id: 'valentine', name: "Valentine's Day", emoji: '💖', test: function (d) { return md(d, 2, 12, 2, 15); }, target: function (d) { return new Date(d.getFullYear(), 1, 14); },
      bar: '#9d174d', stripe: ['#f9a8d4', '#9d174d'], ink: '#ffffff', accent: '#E91E63', accent2: '#F48FB1', garland: 'hearts', gcols: ['#ffffff', '#FBCFE8', '#F472B6'],
      countdown: "Valentine's Day in", onday: "Happy Valentine's Day!", hunt: 'hearts', huntIcon: function () { return ART.heart.replace('ch-beat', ''); },
      deco: [{ art: 'heart', at: 'hat', k: 0.7, lift: 0.1 }, { art: 'heart', at: 'hat', k: 0.32, dx: 0.9, dy: -0.6, cls: 'ch-float', delay: 0.4 }], fx: 'hearts', burst: ['#E91E63', '#F48FB1', '#ffffff'], sound: 'chime', trail: 'hearts',
      greet: "Happy Valentine's from {brand}! 5 hearts are hiding 💌" },
    { id: 'ghindependence', name: "Ghana's Independence Day", emoji: '🇬🇭', country: 'gh', test: function (d) { return md(d, 3, 4, 3, 7); }, target: function (d) { return new Date(d.getFullYear(), 2, 6); },
      bar: '#006B3F', stripe: ['#CE1126', '#FCD116'], ink: '#ffffff', accent: '#FCD116', accent2: '#006B3F', garland: 'bunting', gcols: ['#CE1126', '#FCD116', '#006B3F'],
      countdown: 'Independence Day in', onday: 'Happy Independence Day, Ghana!', hunt: 'black stars', huntIcon: function () { return ART.star('#111'); },
      deco: [{ art: 'flagGH', at: 'hat', k: 1.0, lift: 0.15 }], fx: 'confetti', burst: ['#CE1126', '#FCD116', '#006B3F', '#111'], sound: 'chime', trail: 'flag',
      greet: 'Happy Independence Day, Ghana! 🇬🇭 Find 5 Black Stars' },
    { id: 'eid-fitr', name: 'Eid al-Fitr', emoji: '🌙', test: function (d) { return lunar(EID_FITR, d, 1, 2); }, target: function (d) { return lunarDay(EID_FITR, d.getFullYear()); },
      bar: '#1F5C45', stripe: ['#E3A72F', '#1F5C45'], ink: '#ffffff', accent: '#F9C74F', accent2: '#1F5C45', garland: 'lanterns', gcols: ['#2E7D5B', '#B8860B', '#7B1FA2'],
      countdown: 'Eid in', onday: 'Eid Mubarak!', hunt: 'lanterns', huntIcon: function () { return ART.lantern.replace('ch-swing', ''); },
      deco: [{ art: 'crescent', at: 'hat', k: 1.05, lift: 0.1 }, { art: 'lantern', at: 'box', x: 1.03, y: -0.05, s: 0.07, top: true }], fx: 'sparkles', burst: ['#F9C74F', '#ffffff', '#1F5C45'], sound: 'chime', trail: 'gold',
      greet: 'Eid Mubarak from {brand}! 5 lanterns are glowing somewhere 🏮' },
    { id: 'easter', name: 'Easter', emoji: '🐣', test: function (d) { var e = easterSunday(d.getFullYear()); return within(d, addDays(e, -2), addDays(e, 1)); }, target: function (d) { return easterSunday(d.getFullYear()); },
      bar: '#6d28d9', stripe: ['#F9A8D4', '#FDE68A'], ink: '#ffffff', accent: '#F48FB1', accent2: '#81C784', garland: 'eggs', gcols: ['#F8BBD0', '#B3E5FC', '#FFF59D', '#C5E1A5'],
      countdown: 'Easter in', onday: 'Happy Easter!', hunt: 'eggs', huntIcon: function (i) { var p = [['#F8BBD0', '#fff'], ['#B3E5FC', '#fff'], ['#FFF59D', '#FB8C00'], ['#C5E1A5', '#fff']][i % 4]; return ART.egg(p[0], p[1]); },
      deco: [{ art: 'bunny', at: 'hat', k: 0.8 }, { art: 'eggs', at: 'box', x: 1.08, y: 1.12, s: 0.15, bottom: true }], fx: 'petals', burst: ['#F8BBD0', '#B3E5FC', '#FFF59D', '#C5E1A5'], sound: 'chime', trail: 'petals',
      greet: 'Happy Easter from {brand}! Egg hunt: 5 eggs are hidden 🥚' },
    { id: 'eid-adha', name: 'Eid al-Adha', emoji: '🌙', test: function (d) { return lunar(EID_ADHA, d, 1, 2); }, target: function (d) { return lunarDay(EID_ADHA, d.getFullYear()); },
      bar: '#1F5C45', stripe: ['#E3A72F', '#1F5C45'], ink: '#ffffff', accent: '#F9C74F', accent2: '#1F5C45', garland: 'lanterns', gcols: ['#2E7D5B', '#B8860B', '#7B1FA2'],
      countdown: 'Eid in', onday: 'Eid Mubarak!', hunt: 'lanterns', huntIcon: function () { return ART.lantern.replace('ch-swing', ''); },
      deco: [{ art: 'crescent', at: 'hat', k: 1.05, lift: 0.1 }, { art: 'lantern', at: 'box', x: 1.03, y: -0.05, s: 0.07, top: true }], fx: 'sparkles', burst: ['#F9C74F', '#ffffff', '#1F5C45'], sound: 'chime', trail: 'gold',
      greet: 'Eid Mubarak from {brand}! 5 lanterns are glowing somewhere 🏮' },
    { id: 'ngindependence', name: "Nigeria's Independence Day", emoji: '🇳🇬', country: 'ng', test: function (d) { return md(d, 9, 30, 10, 2); }, target: function (d) { return new Date(d.getFullYear(), 9, 1); },
      bar: '#008751', stripe: ['#ffffff', '#008751'], ink: '#ffffff', accent: '#ffffff', accent2: '#008751', garland: 'bunting', gcols: ['#008751', '#ffffff', '#008751'],
      countdown: 'Independence Day in', onday: 'Happy Independence Day, Nigeria!', hunt: 'stars', huntIcon: function () { return ART.star('#008751'); },
      deco: [{ art: 'flagNG', at: 'hat', k: 1.0, lift: 0.15 }], fx: 'confetti', burst: ['#008751', '#ffffff', '#E3A72F'], sound: 'chime', trail: 'flag',
      greet: 'Happy Independence Day, Nigeria! 🇳🇬 Find 5 hidden stars' },
    { id: 'blackfriday', name: 'Black Friday', emoji: '🖤', test: function (d) { var b = blackFriday(d.getFullYear()); return within(d, b, addDays(b, 3)); }, target: function (d) { return addDays(blackFriday(d.getFullYear()), 4); }, untilEnd: true,
      bar: '#111111', stripe: ['#E3A72F', '#111111'], ink: '#ffffff', accent: '#E3A72F', accent2: '#111111', garland: 'stars', gcols: ['#E3A72F', '#ffffff'],
      countdown: 'Deals end in', onday: 'Black Friday', hunt: 'gold tags', huntIcon: function () { return ART.saleTag.replace('ch-swing', ''); },
      deco: [{ art: 'saleTag', at: 'box', x: 1.05, y: -0.15, s: 0.12, top: true }, { art: 'sparkle:#E3A72F', at: 'hat', k: 0.45 }], fx: 'sparkles', burst: ['#E3A72F', '#ffffff', '#111111'], sound: 'pop', trail: 'gold',
      greet: 'Black Friday at {brand}! 5 gold tags are hidden 🏷️' }
  ];
  var HUNT_TOTAL = 5;

  // ───────────────────────── styles ─────────────────────────
  var F = 'system-ui,-apple-system,"Segoe UI",Roboto,sans-serif';
  var CSS = '.ch-wrap{position:relative;display:inline-block;line-height:0;vertical-align:middle;cursor:pointer;-webkit-tap-highlight-color:transparent}' +
    '.ch-wrap>img{display:block;transition:transform .35s cubic-bezier(.3,1.6,.5,1)}.ch-wrap:active>img{transform:scale(.94)}' +
    '.ch-layer{position:absolute;inset:0;pointer-events:none;overflow:visible;z-index:2}' +
    '.ch-wrap>img.ch-hidden{display:none}.ch-logo-img{display:block;height:30px;width:auto;max-width:none;border-radius:8px;box-shadow:0 2px 10px rgba(0,0,0,.45)}' +
    '@media (max-width:440px){.appbar .ch-logo-img{height:27px}}' +
    '.ch-hero{position:relative;display:block;border-radius:16px;overflow:hidden;margin:18px 0 0;aspect-ratio:4/1;background:#2a0b0e;box-shadow:0 12px 30px rgba(0,0,0,.45);cursor:pointer;-webkit-tap-highlight-color:transparent}' +
    '.ch-hero>img{display:block;width:100%;height:100%;object-fit:cover;object-position:50% 48%;max-width:none}' +
    '.ch-hero-bulb{position:absolute;width:3.2%;aspect-ratio:1;transform:translate(-50%,-50%);border-radius:50%;background:radial-gradient(circle,rgba(255,240,200,.95) 0,rgba(255,200,120,.45) 30%,rgba(255,160,80,0) 70%);mix-blend-mode:screen;animation:ch-bulb-tw 1.6s ease-in-out infinite;pointer-events:none}' +
    '@keyframes ch-bulb-tw{0%,100%{opacity:.15}50%{opacity:.95}}' +
    '.ch-hero-tag{position:absolute;left:12px;bottom:10px;padding:5px 10px;border-radius:999px;background:rgba(0,0,0,.45);color:#fff;font:700 12px/1 ' + F + ';letter-spacing:.02em;backdrop-filter:blur(4px)}' +
    '.ch-hero-x{all:unset;position:absolute;top:8px;right:8px;width:28px;height:28px;border-radius:50%;display:grid;place-items:center;background:rgba(0,0,0,.45);color:#fff;font:700 13px/1 ' + F + ';cursor:pointer}' +
    '.ch-doodle-wrap{position:absolute;inset:0;pointer-events:none;z-index:1;line-height:0}.ch-doodle-wrap>svg.ch-doodle{display:block;width:100%!important;height:100%!important;max-width:none;overflow:visible}' +
    '.appbar .ch-wrap{flex:none}.appbar .ch-doodled>img{height:26px;width:auto;max-width:none}' +
    '.ch-item{position:absolute;display:block;opacity:0;animation:ch-in .7s cubic-bezier(.2,.8,.2,1) forwards}' +
    '.ch-item svg{width:100%;height:auto;display:block;overflow:visible}' +
    '.ch-wrap.ch-poke .ch-item:first-child{animation:ch-flip .9s cubic-bezier(.3,1.4,.5,1)}' +
    '@keyframes ch-flip{0%{opacity:1;transform:none}40%{opacity:1;transform:translateY(-70%) rotate(-200deg)}100%{opacity:1;transform:none}}' +
    '@keyframes ch-in{from{opacity:0;transform:translateY(-30%) scale(.6)}to{opacity:1;transform:none}}' +
    '.ch-sway{transform-origin:20% 85%;animation:ch-sway 3.2s ease-in-out infinite}@keyframes ch-sway{0%,100%{transform:rotate(-7deg)}50%{transform:rotate(5deg)}}' +
    '.ch-swing{transform-origin:50% 0;animation:ch-swing 2.8s ease-in-out infinite}@keyframes ch-swing{0%,100%{transform:rotate(-9deg)}50%{transform:rotate(9deg)}}' +
    '.ch-beat{transform-box:fill-box;transform-origin:50% 55%;animation:ch-beat 1.2s ease-in-out infinite}@keyframes ch-beat{0%,40%,100%{transform:scale(1)}20%{transform:scale(1.15)}30%{transform:scale(.96)}}' +
    '.ch-float svg{animation:ch-float 3.4s ease-in-out infinite}@keyframes ch-float{0%{transform:translateY(0);opacity:0}25%{opacity:1}100%{transform:translateY(-140%);opacity:0}}' +
    '.ch-twinkle{transform-box:fill-box;transform-origin:50% 50%;animation:ch-twinkle 1.8s ease-in-out infinite}@keyframes ch-twinkle{0%,100%{transform:scale(.6);opacity:.5}50%{transform:scale(1);opacity:1}}' +
    '.ch-bulb{animation:ch-bulb 1.35s steps(1) infinite}@keyframes ch-bulb{0%,100%{opacity:1}50%{opacity:.3}}' +
    '.ch-wave{transform-origin:8% 50%;animation:ch-wave 1.6s ease-in-out infinite}@keyframes ch-wave{0%,100%{transform:skewY(0) scaleX(1)}50%{transform:skewY(-4deg) scaleX(.96)}}' +
    '.ch-flutter{transform-box:fill-box;transform-origin:50% 0;animation:ch-flutter 1.8s ease-in-out infinite}@keyframes ch-flutter{0%,100%{transform:skewX(0)}50%{transform:skewX(10deg)}}' +
    '.ch-bob{transform-box:fill-box;animation:ch-bob 2.6s ease-in-out infinite}@keyframes ch-bob{0%,100%{transform:translateY(0)}50%{transform:translateY(-12%)}}' +
    '.ch-flicker{animation:ch-flicker 1.9s ease-in-out infinite}@keyframes ch-flicker{0%,100%{opacity:1}45%{opacity:.7}55%{opacity:.95}}' +
    // top bar
    '.ch-bar{position:relative;z-index:1000;color:var(--ch-ink);font:600 14px/1.25 ' + F + ';background:var(--ch-bar)}' +
    '.ch-bar::before{content:"";display:block;height:4px;background:repeating-linear-gradient(-45deg,var(--ch-s1) 0 10px,var(--ch-s2) 10px 20px)}' +
    '.ch-bar .ch-in{display:flex;align-items:center;gap:10px;padding:8px 14px;max-width:1280px;margin:0 auto;flex-wrap:wrap}' +
    '.ch-t{display:flex;align-items:center;gap:8px;flex:1 1 auto;min-width:0}.ch-t>b{font-size:18px}' +
    '.ch-cd{display:inline-flex;gap:4px;font-variant-numeric:tabular-nums}.ch-cd span{background:rgba(0,0,0,.28);border-radius:7px;padding:3px 6px 2px;min-width:32px;text-align:center;font-weight:800}.ch-cd small{display:block;font-size:9px;opacity:.75;font-weight:600;letter-spacing:.06em;text-transform:uppercase}' +
    '.ch-btn{all:unset;box-sizing:border-box;cursor:pointer;display:inline-flex;align-items:center;justify-content:center;gap:6px;padding:7px 13px;border-radius:999px;background:rgba(255,255,255,.16);font:700 13px/1 ' + F + ';white-space:nowrap}.ch-btn:hover{background:rgba(255,255,255,.26)}.ch-btn:focus-visible,.ch-ico:focus-visible,.ch-chip:focus-visible{outline:2px solid currentColor;outline-offset:2px}' +
    '.ch-btn.solid{background:var(--ch-ink);color:var(--ch-bar)}' +
    '.ch-ico{all:unset;cursor:pointer;width:30px;height:30px;border-radius:50%;display:grid;place-items:center;background:rgba(255,255,255,.14);font-size:14px;flex:0 0 auto}' +
    '.ch-garland{position:absolute;left:0;right:0;top:100%;pointer-events:none;overflow:hidden;line-height:0}' +
    '.ch-bar.ch-gone{display:none}' +
    '@media (max-width:560px){.ch-bar .ch-cd small{display:none}.ch-bar .ch-msg{font-size:13px}.ch-bar .ch-in{gap:8px}}' +
    // chip + sheet (apps)
    '.ch-chip{all:unset;box-sizing:border-box;cursor:pointer;flex:0 0 auto;height:30px;min-width:30px;padding:0 8px;border-radius:999px;display:inline-flex;align-items:center;gap:5px;background:var(--ch-bar);color:var(--ch-ink);font:800 12px/1 ' + F + ';font-variant-numeric:tabular-nums;box-shadow:inset 0 0 0 1px rgba(255,255,255,.18)}.ch-chip b{font-size:15px;font-weight:400}' +
    '.ch-hostgar{position:absolute;left:0;right:0;top:100%;height:20px;pointer-events:none;overflow:hidden;line-height:0}' +
    '.ch-sheet{position:fixed;left:50%;bottom:calc(var(--tabbar-h,0px) + env(safe-area-inset-bottom,0px) + 12px);transform:translate(-50%,24px);width:min(440px,calc(100vw - 20px));z-index:2147482500;opacity:0;pointer-events:none;transition:opacity .25s,transform .35s cubic-bezier(.2,.8,.2,1);color:var(--ch-ink);background:var(--ch-bar);border-radius:20px;overflow:hidden;font:500 14px/1.4 ' + F + ';box-shadow:0 18px 50px rgba(0,0,0,.45)}' +
    '.ch-sheet.on{opacity:1;transform:translate(-50%,0);pointer-events:auto}' +
    '.ch-sheet::before{content:"";display:block;height:5px;background:repeating-linear-gradient(-45deg,var(--ch-s1) 0 10px,var(--ch-s2) 10px 20px)}' +
    '.ch-sheet .in{padding:16px 16px 14px;display:grid;gap:12px}.ch-sheet h4{margin:0;font:800 18px/1.2 ' + F + ';display:flex;gap:8px;align-items:center}.ch-sheet h4 .ch-ico{margin-left:auto}' +
    '.ch-prog{display:flex;gap:6px}.ch-prog i{flex:1;height:8px;border-radius:4px;background:rgba(255,255,255,.18)}.ch-prog i.f{background:var(--ch-ink)}' +
    '.ch-row{display:flex;gap:8px;flex-wrap:wrap}.ch-sheet .ch-cd span{background:rgba(0,0,0,.25)}' +
    '.ch-sheet .by{font-size:11px;opacity:.65;text-align:right}' +
    // hunt
    '.ch-hunt-layer{position:absolute;left:0;top:0;width:100%;height:0;z-index:900;pointer-events:none;overflow:hidden}' +
    '.ch-find{position:absolute;width:34px;height:34px;pointer-events:auto;cursor:pointer;border:0;padding:0;background:none;-webkit-tap-highlight-color:transparent;animation:ch-peek 2.4s ease-in-out infinite}' +
    '.ch-find svg{width:100%;height:100%;filter:drop-shadow(0 3px 3px rgba(0,0,0,.35))}.ch-find:hover{transform:scale(1.2)}.ch-find:focus-visible{outline:2px dashed currentColor;outline-offset:4px}' +
    '.ch-find::after{content:"";position:absolute;inset:-10px}.ch-find.peek-l{left:-13px}.ch-find.peek-r{right:-13px}' +
    '@keyframes ch-peek{0%,100%{transform:translateY(0) rotate(-8deg)}50%{transform:translateY(-6px) rotate(8deg)}}' +
    '.ch-find.got{animation:ch-got .55s cubic-bezier(.3,1.5,.5,1) forwards;pointer-events:none}@keyframes ch-got{to{transform:scale(2) rotate(25deg);opacity:0}}' +
    '.ch-toast{position:fixed;left:50%;top:calc(env(safe-area-inset-top,0px) + 14px);transform:translate(-50%,-180%);z-index:2147483001;background:#141414;color:#fff;font:600 14px/1.3 ' + F + ';padding:10px 16px;border-radius:999px;box-shadow:0 10px 30px rgba(0,0,0,.3);transition:transform .45s cubic-bezier(.2,.8,.2,1);max-width:calc(100vw - 24px);text-align:center;pointer-events:none}.ch-toast.on{transform:translate(-50%,0)}' +
    '.ch-win{position:fixed;inset:0;z-index:2147483002;display:grid;place-items:center;background:rgba(0,0,0,.5);opacity:0;transition:opacity .35s}.ch-win.on{opacity:1}' +
    '.ch-win .card{background:var(--ch-bar);color:var(--ch-ink);border-radius:24px;overflow:hidden;max-width:340px;width:calc(100% - 40px);text-align:center;font:500 15px/1.45 ' + F + ';box-shadow:0 24px 60px rgba(0,0,0,.45);transform:scale(.85);transition:transform .45s cubic-bezier(.3,1.5,.5,1)}.ch-win.on .card{transform:none}' +
    '.ch-win .card::before{content:"";display:block;height:6px;background:repeating-linear-gradient(-45deg,var(--ch-s1) 0 10px,var(--ch-s2) 10px 20px)}.ch-win .body{padding:24px 24px 18px}' +
    '.ch-win .big{font-size:54px;line-height:1}.ch-win h3{font:800 22px/1.2 ' + F + ';margin:10px 0 6px}.ch-win .ch-btn{margin-top:16px;padding:10px 22px}.ch-win .by{margin-top:12px;font-size:11px;opacity:.6}' +
    '.ch-fx{position:fixed;inset:0;pointer-events:none;z-index:2147480000}' +
    '@media (prefers-reduced-motion:reduce){.ch-item,.ch-item *,.ch-find,.ch-bar *,.ch-hostgar *{animation:none!important;opacity:1}}';

  // ───────────────────────── state ─────────────────────────
  var BKEY = detectBrand(), brand = BRANDS[BKEY] || BRANDS.webcrest;
  var opt = function (n, d) { return attr(n, brand[n] != null ? String(brand[n]) : d); };
  var countries = attr('country', 'gh,ng').toLowerCase().split(/[\s,]+/), skip = attr('skip', '').toLowerCase().split(/[\s,]+/);
  var SOUND_KEY = opt('soundKey', 'ch-sound'), OFF_KEY = opt('offKey', 'ch-off');
  var current = null, fx = null, today = now(), dayKey = today.getFullYear() + '-' + (today.getMonth() + 1) + '-' + today.getDate();
  var soundOn = function () { return on('sound', 'on') && store.get(SOUND_KEY) !== 'off'; };
  var huntAvoid = new RegExp(opt('huntAvoid', '^/(admin|checkout|pay)'), 'i');
  function yearOf(d) { return d.getMonth() === 11 ? d.getFullYear() + 1 : d.getFullYear(); }
  function fill(s) { return String(s).replace(/\{brand\}/g, brand.name).replace(/\{year\}/g, yearOf(today)); }
  function emit(n, detail) { try { window.dispatchEvent(new CustomEvent(n, { detail: detail })); } catch (e) {} }
  function el(tag, cls, html) { var e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; }
  function activeTheme(date) {
    var q = /[?&]holiday=([\w-]+)/.exec(location.search);
    if (q) { var f = q[1].toLowerCase(); if (f === 'off' || f === 'none') return null; for (var j = 0; j < THEMES.length; j++) if (THEMES[j].id === f) return THEMES[j]; }
    var d = date || today;
    for (var i = 0; i < THEMES.length; i++) { var t = THEMES[i]; if (skip.indexOf(t.id) >= 0 || (t.country && countries.indexOf(t.country) < 0)) continue; if (t.test(d)) return t; }
    return null;
  }

  // ───────────────────────── sound (Web Audio, only after a tap) ─────────────────────────
  var AC = null;
  function ac() { if (!AC) { var C = window.AudioContext || window.webkitAudioContext; if (!C) return null; AC = new C(); } if (AC.state === 'suspended') AC.resume(); return AC; }
  function tone(f, t0, dur, type, vol) { var a = ac(); if (!a) return; var o = a.createOscillator(), g = a.createGain(); o.type = type || 'sine'; o.frequency.value = f; g.gain.setValueAtTime(0, a.currentTime + t0); g.gain.linearRampToValueAtTime(vol || 0.08, a.currentTime + t0 + 0.01); g.gain.exponentialRampToValueAtTime(0.0001, a.currentTime + t0 + dur); o.connect(g); g.connect(a.destination); o.start(a.currentTime + t0); o.stop(a.currentTime + t0 + dur + 0.05); }
  function noise(t0, dur, vol) { var a = ac(); if (!a) return; var b = a.createBuffer(1, Math.floor(a.sampleRate * dur), a.sampleRate), d = b.getChannelData(0); for (var i = 0; i < d.length; i++) d[i] = (R() * 2 - 1) * Math.pow(1 - i / d.length, 3); var s = a.createBufferSource(), g = a.createGain(), f = a.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 1800; s.buffer = b; g.gain.value = vol || 0.15; s.connect(f); f.connect(g); g.connect(a.destination); s.start(a.currentTime + t0); }
  function play(kind) {
    if (!soundOn() || RM) return;
    var k = kind || (current && current.sound);
    if (k === 'bells') [1318.5, 1975.5, 2637].forEach(function (f, i) { tone(f, i * 0.07, 0.7, 'sine', 0.05); tone(f * 2.01, i * 0.07, 0.35, 'sine', 0.015); });
    else if (k === 'pop') { noise(0, 0.25, 0.18); tone(220, 0, 0.18, 'triangle', 0.05); }
    else if (k === 'find') [880, 1174.7, 1568].forEach(function (f, i) { tone(f, i * 0.06, 0.28, 'triangle', 0.05); });
    else if (k === 'win') [523.3, 659.3, 784, 1046.5, 1318.5].forEach(function (f, i) { tone(f, i * 0.11, 0.5, 'triangle', 0.06); });
    else [1046.5, 1568].forEach(function (f, i) { tone(f, i * 0.08, 0.5, 'sine', 0.05); });
  }

  // ───────────────────────── canvas effects ─────────────────────────
  function FX() {
    var c = el('canvas', 'ch-fx'); document.body.appendChild(c);
    var x = c.getContext('2d'), W, H, dpr = Math.min(SMALL ? 1.5 : 2, window.devicePixelRatio || 1), P = [], hidden = document.hidden, running = false, ambient = null, ambientUntil = 0, nextRocket = 0, cap = SMALL ? 60 : 140;
    var size = function () { W = c.width = innerWidth * dpr; H = c.height = innerHeight * dpr; c.style.width = innerWidth + 'px'; c.style.height = innerHeight + 'px'; };
    size(); addEventListener('resize', size); document.addEventListener('visibilitychange', function () { hidden = document.hidden; if (!hidden) kick(); });
    function kick() { if (!running && !hidden) { running = true; requestAnimationFrame(loop); } }
    var shapes = {
      heart: function (s) { x.beginPath(); x.moveTo(0, s * 0.3); x.bezierCurveTo(0, 0, -s * 0.5, 0, -s * 0.5, s * 0.3); x.bezierCurveTo(-s * 0.5, s * 0.6, 0, s * 0.75, 0, s); x.bezierCurveTo(0, s * 0.75, s * 0.5, s * 0.6, s * 0.5, s * 0.3); x.bezierCurveTo(s * 0.5, 0, 0, 0, 0, s * 0.3); x.fill(); },
      star: function (s) { x.beginPath(); for (var i = 0; i < 10; i++) { var r = i % 2 ? s * 0.45 : s, a = i * Math.PI / 5 - Math.PI / 2; x.lineTo(Math.cos(a) * r, Math.sin(a) * r); } x.closePath(); x.fill(); },
      dot: function (s) { x.beginPath(); x.arc(0, 0, s, 0, 7); x.fill(); },
      rect: function (s, p) { var k = Math.abs(Math.cos(p.rot * 2)); x.fillRect(-s, -s * 0.6 * k, s * 2, s * 1.2 * k + 0.5); },
      petal: function (s) { x.beginPath(); x.ellipse(0, 0, s, s * 0.55, 0, 0, 7); x.fill(); },
      // Christmas ornament: shaded ball, gold cap and a short string.
      bauble: function (s, p) {
        x.strokeStyle = 'rgba(255,236,170,.7)'; x.lineWidth = Math.max(1, s * 0.08);
        x.beginPath(); x.moveTo(0, -s * 1.15); x.lineTo(0, -s * 1.9); x.stroke();
        x.fillStyle = '#D9A93A'; x.fillRect(-s * 0.3, -s * 1.2, s * 0.6, s * 0.32);
        var g = x.createRadialGradient(-s * 0.35, -s * 0.4, s * 0.1, 0, 0, s);
        g.addColorStop(0, p.hi); g.addColorStop(0.45, p.c); g.addColorStop(1, p.lo);
        x.fillStyle = g; x.beginPath(); x.arc(0, 0, s, 0, 7); x.fill();
        x.fillStyle = 'rgba(255,255,255,.55)'; x.beginPath(); x.ellipse(-s * 0.38, -s * 0.42, s * 0.22, s * 0.13, -0.6, 0, 7); x.fill();
      },
      gstar: function (s) {
        var g = x.createLinearGradient(0, -s, 0, s); g.addColorStop(0, '#FFE9A3'); g.addColorStop(1, '#D9A93A');
        x.fillStyle = g; x.beginPath();
        for (var i = 0; i < 10; i++) { var r = i % 2 ? s * 0.42 : s, a = i * Math.PI / 5 - Math.PI / 2; x.lineTo(Math.cos(a) * r, Math.sin(a) * r); }
        x.closePath(); x.fill();
      },
      twinkle: function (s, p) {
        var k = 0.55 + 0.45 * Math.sin(p.life * 0.12 + p.ph); x.globalAlpha *= k; x.fillStyle = '#fff';
        x.beginPath(); x.moveTo(0, -s); x.quadraticCurveTo(0, 0, s, 0); x.quadraticCurveTo(0, 0, 0, s); x.quadraticCurveTo(0, 0, -s, 0); x.quadraticCurveTo(0, 0, 0, -s); x.fill();
      },
      flake: function (s, p) { x.strokeStyle = p.c; x.lineWidth = Math.max(1, s * 0.25); x.beginPath(); for (var i = 0; i < 3; i++) { var a = i * Math.PI / 3; x.moveTo(-Math.cos(a) * s, -Math.sin(a) * s); x.lineTo(Math.cos(a) * s, Math.sin(a) * s); } x.stroke(); }
    };
    function add(p) { if (P.length > cap * 3) return; p.life = 0; P.push(p); kick(); }
    function loop(t) {
      if (hidden) { running = false; return; }
      x.clearRect(0, 0, W, H);
      if (ambient && t < ambientUntil) ambient(t);
      var dim = document.querySelector('.sheet') ? 0.18 : 1;
      for (var i = P.length - 1; i >= 0; i--) {
        var p = P[i]; p.life++;
        p.vy += p.g || 0; if (p.drag) { p.vx *= p.drag; p.vy *= p.drag; }
        if (p.sway) { p.ph += 0.03; p.x += Math.sin(p.ph) * p.sway; }
        p.x += p.vx || 0; p.y += p.vy || 0; p.rot = (p.rot || 0) + (p.vr || 0);
        x.globalAlpha = (p.max ? Math.max(0, 1 - p.life / p.max) : 1) * (p.a == null ? 1 : p.a) * (p.amb ? dim : 1); x.fillStyle = p.c;
        x.save(); x.translate(p.x, p.y); x.rotate(p.rot); shapes[p.sh](p.s, p); x.restore();
        if ((p.max && p.life > p.max) || p.y > H + 40 || p.y < -80 || p.x < -80 || p.x > W + 80) P.splice(i, 1);
      }
      x.globalAlpha = 1;
      if (P.length || (ambient && t < ambientUntil)) requestAnimationFrame(loop); else { running = false; x.clearRect(0, 0, W, H); }
    }
    var api = {
      burst: function (cx, cy, cols, kind, n) {
        cx *= dpr; cy *= dpr; n = n || 34;
        for (var i = 0; i < n; i++) {
          var ang = R() * Math.PI * 2, sp = (2 + R() * 6) * dpr, sh = kind === 'hearts' ? 'heart' : kind === 'snow' ? (R() < 0.5 ? 'flake' : 'dot') : kind === 'stars' ? 'star' : kind === 'petals' ? 'petal' : (R() < 0.5 ? 'rect' : 'star');
          add({ x: cx, y: cy, vx: Math.cos(ang) * sp, vy: Math.sin(ang) * sp - 2 * dpr, g: 0.16 * dpr, drag: 0.975, s: (3 + R() * 4) * dpr, c: cols[(R() * cols.length) | 0], rot: R() * 6, vr: (R() - 0.5) * 0.3, max: 60 + R() * 40, sh: sh });
        }
      },
      firework: function (cx, cy, col) { for (var i = 0; i < 44; i++) { var a = (i / 44) * Math.PI * 2, sp = (2 + R() * 3.2) * dpr; add({ x: cx * dpr, y: cy * dpr, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp, g: 0.04 * dpr, drag: 0.97, s: 1.8 * dpr, c: col, max: 60 + R() * 25, sh: 'dot' }); } },
      trail: function (px, py, kind, cols) {
        var sh = kind === 'hearts' ? 'heart' : kind === 'snow' ? 'flake' : kind === 'petals' ? 'petal' : kind === 'flag' ? 'rect' : 'star';
        add({ x: px * dpr, y: py * dpr, vx: (R() - 0.5) * 0.8 * dpr, vy: (0.4 + R() * 0.6) * dpr, s: (2 + R() * 3) * dpr, c: cols[(R() * cols.length) | 0], rot: R() * 6, vr: 0.05, max: 40, sh: sh, a: 0.9 });
      },
      ambient: function (kind, cols, ms) {
        ambientUntil = performance.now() + ms;
        ambient = function (t) {
          if (kind === 'xmas') {
            if (P.length < Math.min(SMALL ? 9 : 16, innerWidth / 40) && R() < 0.03) {
              var r = R(), base = { x: R() * W, y: -30 * dpr, vy: (0.35 + R() * 0.45) * dpr, sway: 0.35 * dpr, ph: R() * 6, rot: (R() - 0.5) * 0.5, amb: 1 };
              if (r < 0.4) { base.sh = 'gstar'; base.s = (5 + R() * 4) * dpr; base.vr = (R() - 0.5) * 0.012; base.a = 0.95; }
              else if (r < 0.75) { var pal = [['#E53935', '#FF8A80', '#7F1414'], ['#2E9E5B', '#9BE7B8', '#0E4A28'], ['#D9A93A', '#FFF0B8', '#7A5A10']][(R() * 3) | 0]; base.sh = 'bauble'; base.s = (5 + R() * 3.5) * dpr; base.c = pal[0]; base.hi = pal[1]; base.lo = pal[2]; base.rot = (R() - 0.5) * 0.3; base.a = 0.95; }
              else { base.sh = 'twinkle'; base.s = (3 + R() * 3) * dpr; base.a = 0.9; base.vy *= 0.7; }
              add(base);
            }
          }
          else if (kind === 'snow') { if (P.length < Math.min(cap, innerWidth / 9)) add({ x: R() * W, y: -10, vy: (0.4 + R() * 0.9) * dpr, sway: 0.5 * dpr, ph: R() * 6, s: (1 + R() * 2.4) * dpr, c: '#fff', a: 0.55 + R() * 0.45, sh: 'dot' }); }
          else if (kind === 'hearts') { if (R() < 0.05) add({ x: R() * W, y: H + 20, vy: -(0.8 + R()) * dpr, sway: 0.6 * dpr, ph: R() * 6, s: (8 + R() * 10) * dpr, c: cols[(R() * cols.length) | 0], a: 0.8, sh: 'heart' }); }
          else if (kind === 'petals') { if (R() < 0.1) add({ x: R() * W, y: -10, vx: 0.4 * dpr, vy: (0.7 + R()) * dpr, sway: 0.6 * dpr, ph: R() * 6, rot: R() * 6, vr: 0.03, s: (5 + R() * 6) * dpr, c: cols[(R() * cols.length) | 0], a: 0.9, sh: 'petal' }); }
          else if (kind === 'sparkles') { if (R() < 0.14) add({ x: R() * W, y: R() * H * 0.7, s: (3 + R() * 4) * dpr, c: cols[(R() * cols.length) | 0], max: 70, sh: 'star' }); }
          else if (kind === 'confetti') { if (R() < 0.35) add({ x: R() * W, y: -10, vx: (R() - 0.5) * 2 * dpr, vy: (2 + R() * 2) * dpr, rot: R() * 6, vr: (R() - 0.5) * 0.3, s: (3 + R() * 3) * dpr, c: cols[(R() * cols.length) | 0], sh: 'rect' }); }
          else if (kind === 'fireworks' && t > nextRocket) { api.firework(innerWidth * (0.15 + R() * 0.7), innerHeight * (0.12 + R() * 0.3), cols[(R() * cols.length) | 0]); nextRocket = t + 700 + R() * 700; }
        };
        kick();
      }
    };
    return api;
  }

  // ───────────────────────── logo decoration + tap to celebrate ─────────────────────────
  function artFor(name, extra) { if (name.indexOf('sparkle:') === 0) return ART.sparkle(name.slice(8)); if (name === 'lights') return ART.lights(extra || 9); return ART[name]; }
  function spotFor(img, b) {
    var src = (img.getAttribute && img.getAttribute('src')) || '', own = img.getAttribute && img.getAttribute('data-holiday-hat');
    if (own) { var p = own.split(',').map(Number); return { hat: { x: p[0], y: p[1], s: p[2] }, area: [0, 0, 1, 1] }; }
    for (var i = 0; i < b.spots.length; i++) if (!b.spots[i].match || src.indexOf(b.spots[i].match) >= 0) return b.spots[i];
    return { hat: { x: 0.2, y: 0.2, s: 0.25 }, area: [0, 0, 1, 1] };
  }
  function place(layer, d, img, b, w, h) {
    var sp = spotFor(img, b), hat = sp.hat, A = sp.area, aw = (A[2] - A[0]) * w, ah = (A[3] - A[1]) * h, k = d.k || 1, size, cx, cy, node = el('span', 'ch-item ' + (d.cls || ''), artFor(d.art, Math.max(5, Math.round(aw / 30))));
    if (d.delay) node.style.animationDelay = (0.15 + d.delay) + 's';
    if (d.at === 'under') { node.style.left = (A[0] * w + aw * 0.02) + 'px'; node.style.width = (aw * 0.96) + 'px'; node.style.top = (A[3] * h - ah * 0.02) + 'px'; }
    else if (d.at === 'hat') { size = hat.s * w * k; cx = hat.x * w + (d.dx || 0) * size; cy = hat.y * h + (d.dy || 0) * size - (d.lift || 0) * size; node.style.width = size + 'px'; node.style.left = (cx - size * (d.art.indexOf('flag') === 0 ? 0.06 : 0.45)) + 'px'; node.style.top = (cy - size * 0.82) + 'px'; }
    else { size = Math.max(10, (d.s || 0.06) * Math.max(aw, ah * 3)); var bx = A[0] * w + d.x * aw, by = A[1] * h + d.y * ah; node.style.width = size + 'px'; node.style.left = (bx - size / 2) + 'px'; node.style.top = (d.top ? by : d.bottom ? by - size * 0.66 : by - size / 2) + 'px'; }
    layer.appendChild(node);
  }
  // ───────────────────────── Doodle: the whole wordmark themed, letter by letter ─────────────────────────
  // Coordinates are in wordmark.png pixels (473 x 80). The letters are repainted
  // through an alpha mask of the logo itself, so the shapes stay exact and the
  // real PNG is still underneath (the crest mark shows through untouched).
  var WM = { w: 473, h: 80, top: 26, bottom: 52, mark: [2, 80],
    letters: [[98, 129], [136, 168], [176, 205], [212, 243], [249, 281], [284, 316], [322, 355], [362, 391], [398, 428], [434, 467]] }; // C R E S T | A R E N A
  var uid = 0;
  function rnd(i) { var x = Math.sin(i * 99.13) * 43758.5453; return x - Math.floor(x); }
  function letterFills(cols, id) { // one solid colour per letter
    return WM.letters.map(function (L, i) { return '<rect x="' + (L[0] - 2) + '" y="0" width="' + (L[1] - L[0] + 4) + '" height="80" fill="' + cols[i % cols.length] + '"/>'; }).join('');
  }
  function sheen(id, col) { // a soft light sweeping across the letters every few seconds
    return '<linearGradient id="' + id + 'sh" x1="0" x2="1"><stop offset="0" stop-color="' + col + '" stop-opacity="0"/><stop offset=".5" stop-color="' + col + '" stop-opacity=".55"/><stop offset="1" stop-color="' + col + '" stop-opacity="0"/></linearGradient>';
  }
  function sweep(id) { return '<rect x="-80" y="0" width="70" height="80" fill="url(#' + id + 'sh)" transform="skewX(-20)"><animate attributeName="x" values="-80;520;520" keyTimes="0;.45;1" dur="5.5s" repeatCount="indefinite"/></rect>'; }
  function sparkles(id, n, col, y0, y1) {
    var s = ''; for (var i = 0; i < n; i++) { var x = 100 + rnd(i + 3) * 365, y = y0 + rnd(i + 11) * (y1 - y0), r = 0.9 + rnd(i + 7) * 1.1;
      s += '<circle cx="' + x.toFixed(1) + '" cy="' + y.toFixed(1) + '" r="' + r.toFixed(2) + '" fill="' + col + '"><animate attributeName="opacity" values="0;1;0" dur="' + (1.4 + rnd(i) * 1.6).toFixed(2) + 's" begin="' + (rnd(i + 5) * 2).toFixed(2) + 's" repeatCount="indefinite"/></circle>'; }
    return s;
  }
  // Snow resting on top of each letter, with a little drip.
  function snowCaps() {
    return WM.letters.map(function (L, i) {
      var a = L[0] - 1.5, b = L[1] + 1.5, m = (a + b) / 2, t = WM.top, drip = i % 3 === 1 ? 'Q' + (m + 3) + ' ' + (t + 6) + ' ' + m + ' ' + (t + 5.2) + ' ' : '';
      return '<path d="M' + a + ' ' + (t + 2.6) + ' C' + a + ' ' + (t - 3.2) + ' ' + b + ' ' + (t - 3.6) + ' ' + b + ' ' + (t + 2.4) + ' Q' + (b - 2) + ' ' + (t + 4) + ' ' + (m + 5) + ' ' + (t + 3.4) + ' ' + drip + 'Q' + (m - 4) + ' ' + (t + 4.4) + ' ' + a + ' ' + (t + 2.6) + 'Z" fill="#fff"/>' +
        '<path d="M' + (a + 2) + ' ' + (t + 2.6) + ' Q' + m + ' ' + (t + 1.2) + ' ' + (b - 2) + ' ' + (t + 2.4) + '" stroke="#cfe6ff" stroke-width=".8" fill="none" opacity=".9"/>';
    }).join('');
  }
  function icicles() {
    var s = '', b = WM.bottom; [1, 2, 6, 8].forEach(function (k, j) { var L = WM.letters[k]; for (var i = 0; i < 3; i++) { var x = L[0] + 4 + i * ((L[1] - L[0] - 8) / 2), len = 3 + rnd(k * 7 + i) * 5;
      s += '<path d="M' + (x - 1.4) + ' ' + b + ' L' + (x + 1.4) + ' ' + b + ' L' + x + ' ' + (b + len) + 'Z" fill="#dff1ff" opacity=".95"><animate attributeName="opacity" values=".95;.6;.95" dur="' + (2 + j * 0.4) + 's" repeatCount="indefinite"/></path>'; } });
    return s;
  }
  // A string of fairy lights draped over the letters.
  function fairyLights() {
    var cols = ['#FF3B30', '#FFD60A', '#34C759', '#0A84FF', '#FF9F0A'], x0 = 92, x1 = 470, y = 4, sag = 6, n = 5, s = '', pts = [];
    var d = 'M' + x0 + ' ' + y; for (var i = 0; i < n; i++) { var a = x0 + (x1 - x0) * i / n, b = x0 + (x1 - x0) * (i + 1) / n; d += ' Q' + ((a + b) / 2) + ' ' + (y + sag * 2) + ' ' + b + ' ' + y; }
    s += '<path d="' + d + '" stroke="#1d3b26" stroke-width="1.3" fill="none"/>';
    for (var k = 0; k < 15; k++) { var t = (k + 0.5) / 15, x = x0 + (x1 - x0) * t, seg = (t * n) % 1, yy = y + sag * 4 * seg * (1 - seg);
      s += '<g class="ch-bulb" style="animation-delay:' + ((k % 3) * 0.45) + 's"><rect x="' + (x - 1.6) + '" y="' + (yy - 0.6) + '" width="3.2" height="2.6" rx=".8" fill="#1d3b26"/><ellipse cx="' + x.toFixed(1) + '" cy="' + (yy + 4.6).toFixed(1) + '" rx="2.7" ry="3.8" fill="' + cols[k % cols.length] + '"/><ellipse cx="' + (x - 0.8).toFixed(1) + '" cy="' + (yy + 3.4).toFixed(1) + '" rx=".8" ry="1.2" fill="#fff" opacity=".7"/></g>'; }
    return s;
  }
  function flakes(n) {
    var s = ''; for (var i = 0; i < n; i++) { var x = 90 + rnd(i + 21) * 380, r = 0.8 + rnd(i + 31) * 1.2, dur = 4 + rnd(i + 41) * 4;
      s += '<circle cx="' + x.toFixed(1) + '" r="' + r.toFixed(2) + '" fill="#fff" opacity=".85"><animate attributeName="cy" values="-4;84" dur="' + dur.toFixed(2) + 's" begin="-' + (rnd(i + 51) * dur).toFixed(2) + 's" repeatCount="indefinite"/></circle>'; }
    return s;
  }
  function hearts(n) {
    var s = ''; for (var i = 0; i < n; i++) { var x = 100 + rnd(i + 61) * 360, y = 4 + rnd(i + 71) * 16, k = 0.22 + rnd(i) * 0.12;
      s += '<path transform="translate(' + x.toFixed(1) + ' ' + y.toFixed(1) + ') scale(' + k.toFixed(2) + ')" d="M0 6 C0 0 -10 0 -10 6 C-10 12 0 16 0 20 C0 16 10 12 10 6 C10 0 0 0 0 6Z" fill="#ff4d8d"><animateTransform attributeName="transform" type="translate" additive="sum" values="0 0;0 -3;0 0" dur="' + (2 + rnd(i) * 1.5).toFixed(2) + 's" repeatCount="indefinite"/></path>'; }
    return s;
  }
  var DOODLES = {
    christmas: function (id) {
      return { defs: '<pattern id="' + id + 'cane" width="9" height="9" patternUnits="userSpaceOnUse" patternTransform="rotate(40)"><rect width="9" height="9" fill="#fff"/><rect width="4.2" height="9" fill="#E0242E"/><animateTransform attributeName="patternTransform" type="translate" additive="sum" from="0 0" to="9 0" dur="2.4s" repeatCount="indefinite"/></pattern>' +
          '<linearGradient id="' + id + 'pine" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#3ee07f"/><stop offset="1" stop-color="#0d8a45"/></linearGradient>' + sheen(id, '#ffffff'),
        ink: '<rect x="90" y="0" width="193" height="80" fill="url(#' + id + 'cane)"/><rect x="282" y="0" width="191" height="80" fill="url(#' + id + 'pine)"/>' + sparkles(id, 14, '#FFE27A', WM.top + 2, WM.bottom - 2) + sweep(id),
        over: fairyLights() + snowCaps() + icicles() + flakes(7) };
    },
    newyear: function (id) {
      return { defs: '<linearGradient id="' + id + 'gold" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#FFF1B0"/><stop offset=".45" stop-color="#F2C14E"/><stop offset="1" stop-color="#B7791F"/></linearGradient>' + sheen(id, '#ffffff'),
        ink: '<rect x="90" y="0" width="383" height="80" fill="url(#' + id + 'gold)"/>' + sparkles(id, 18, '#ffffff', WM.top + 1, WM.bottom - 1) + sweep(id), over: sparkles(id + 'o', 10, '#F2C14E', 2, 22) };
    },
    valentine: function (id) {
      return { defs: '<linearGradient id="' + id + 'v" x1="0" x2="1"><stop offset="0" stop-color="#ff8fb8"/><stop offset="1" stop-color="#e0245e"/></linearGradient>' + sheen(id, '#ffffff'),
        ink: '<rect x="90" y="0" width="383" height="80" fill="url(#' + id + 'v)"/>' + sweep(id), over: hearts(8) };
    },
    ghindependence: function (id) { return { defs: sheen(id, '#ffffff'), ink: letterFills(['#CE1126', '#FCD116', '#006B3F']) + sweep(id), over: '<path transform="translate(300 8) scale(.16)" d="M50 0 61 35 98 35 68 57 79 92 50 70 21 92 32 57 2 35 39 35Z" fill="#111"/>' }; },
    ngindependence: function (id) { return { defs: sheen(id, '#ffffff'), ink: letterFills(['#008751', '#ffffff']) + sweep(id), over: '' }; },
    'eid-fitr': function (id) { return DOODLES.newyear(id); },
    'eid-adha': function (id) { return DOODLES.newyear(id); },
    easter: function (id) { return { defs: sheen(id, '#ffffff'), ink: letterFills(['#F8BBD0', '#B3E5FC', '#FFF59D', '#C5E1A5', '#D1C4E9']) + sweep(id), over: '' }; },
    blackfriday: function (id) { return DOODLES.newyear(id); }
  };
  // Photo-real 3D renders (glass letters, snow, ornaments, lights): a compact
  // version replaces the header logo, the full one is the Home page banner.
  var DOODLE_ART = {
    christmas: { logo: '/holiday/christmas-logo.webp', hero: '/holiday/christmas-doodle.webp', alt: 'CrestArena in snowy glass letters with Christmas ornaments and lights',
      // where the fairy-light bulbs are in the banner (fractions), so they can twinkle
      bulbs: [[0.2808,0.4264],[0.3105,0.4437],[0.341,0.4452],[0.371,0.4316],[0.3984,0.4174],[0.4273,0.4415],[0.4577,0.4462],[0.4879,0.4354],[0.516,0.4093],[0.544,0.4386],[0.5744,0.4465],[0.6047,0.4386],[0.6328,0.4093],[0.6609,0.4354],[0.691,0.4462],[0.7215,0.4415],[0.7503,0.4174],[0.7777,0.4316],[0.8077,0.4452],[0.8382,0.4437],[0.868,0.4264]] }
  };
  function doodle(wrap, img, theme) {
    var art = DOODLE_ART[theme.id];
    if (art && art.logo && /wordmark\.png/.test(img.getAttribute('src') || '')) {
      var pic = el('img', 'ch-logo-img'); pic.src = art.logo; pic.alt = img.getAttribute('alt') || brand.name; pic.decoding = 'async';
      img.classList.add('ch-hidden'); wrap.insertBefore(pic, img.nextSibling); wrap.classList.add('ch-imgdoodle');
      return;
    }
    var make = DOODLES[theme.id]; if (!make || !/wordmark\.png/.test(img.getAttribute('src') || '')) return;
    var id = 'chd' + (++uid) + '_', d = make(id), src = img.currentSrc || img.src;
    var svg = '<svg class="ch-doodle" viewBox="0 0 ' + WM.w + ' ' + WM.h + '" preserveAspectRatio="none" aria-hidden="true" xmlns="http://www.w3.org/2000/svg">' +
      '<defs><mask id="' + id + 'm" maskUnits="userSpaceOnUse" x="0" y="0" width="' + WM.w + '" height="' + WM.h + '" style="mask-type:alpha"><image href="' + src + '" width="' + WM.w + '" height="' + WM.h + '"/>' +
      '</mask>' + d.defs + '</defs>' +
      '<g mask="url(#' + id + 'm)">' + d.ink + '</g>' + d.over + '</svg>';
    if (RM) svg = svg.replace(/<animate[^>]*\/>/g, ''); // reduce motion: keep the look, drop the movement
    var layer = el('span', 'ch-doodle-wrap', svg);
    wrap.insertBefore(layer, img.nextSibling);
    wrap.classList.add('ch-doodled');
  }
  function decorate(img, theme, b, opts) {
    b = b || brand; theme = theme || current; opts = opts || {};
    if (!img || !theme || img.closest('.ch-wrap')) return;
    var go = function () {
      var w = img.offsetWidth || img.width, h = img.offsetHeight || img.height; if (!w || !h) return false;
      var wrap = el('span', 'ch-wrap'); wrap.setAttribute('data-holiday', theme.id);
      img.parentNode.insertBefore(wrap, img); wrap.appendChild(img);
      var layer = el('span', 'ch-layer'); wrap.appendChild(layer);
      doodle(wrap, img, theme);
      var tight = (b.bar === 'chip' && attr('bar', 'chip') === 'chip');
      var draw = function () { layer.innerHTML = ''; if (wrap.classList.contains('ch-imgdoodle')) return; theme.deco.forEach(function (d) { if (tight && d.at === 'box' && d.x > 1) return; if (d.art === 'lights' && wrap.classList.contains('ch-doodled')) return; place(layer, d, img, b, img.offsetWidth, img.offsetHeight); }); };
      draw();
      if (window.ResizeObserver) { var last = w; new ResizeObserver(function () { if (Math.abs(img.offsetWidth - last) > 2) { last = img.offsetWidth; draw(); } }).observe(img); }
      if (!opts.static) wrap.addEventListener('click', function (e) {
        // The logo is usually a link home. First tap = celebration; a second tap within 1.5 s follows the link.
        var link = wrap.closest('a'), t = Date.now();
        if (link && wrap._t && t - wrap._t < 1500) return;
        wrap._t = t; if (link) e.preventDefault();
        wrap.classList.remove('ch-poke'); void wrap.offsetWidth; wrap.classList.add('ch-poke');
        var r = wrap.getBoundingClientRect(); celebrate(r.left + r.width * spotFor(img, b).hat.x, r.top + r.height * 0.4, theme);
        play();
      });
      return true;
    };
    if (!go()) { if (!img.complete) img.addEventListener('load', function () { go(); }, { once: true }); else setTimeout(go, 300); }
  }
  function ensureHero(theme) {
    var art = DOODLE_ART[theme.id];
    if (!art || !art.hero || BKEY !== 'crestarena' || location.pathname !== '/') return;
    var page = document.querySelector('#view .page');
    if (!page || page.querySelector('.ch-hero') || store.get('ch-hero-hide-' + theme.id + '-' + dayKey) === '1') return;
    var h = el('div', 'ch-hero');
    h.setAttribute('role', 'img'); h.setAttribute('aria-label', art.alt);
    h.innerHTML = '<img src="' + art.hero + '" alt="" decoding="async">' +
      (RM ? '' : art.bulbs.map(function (b, i) { return '<i class="ch-hero-bulb" style="left:' + (b[0] * 100) + '%;top:' + (b[1] * 1.5 - 0.24) * 100 + '%;animation-delay:' + ((i % 4) * 0.37).toFixed(2) + 's"></i>'; }).join('')) +
      '<span class="ch-hero-tag">' + fill(theme.onday || theme.name) + '</span><button class="ch-hero-x" type="button" aria-label="Hide for today">✕</button>';
    // After the tournaments, so offers and cups come first.
    var after = page.querySelector('section[aria-labelledby="tourn"]');
    if (after) after.insertAdjacentElement('afterend', h); else page.appendChild(h);
    h.addEventListener('click', function (e) {
      if (e.target.closest('.ch-hero-x')) { store.set('ch-hero-hide-' + theme.id + '-' + dayKey, '1'); h.remove(); return; }
      celebrate(e.clientX, e.clientY, theme, true); play();
    });
  }
  function celebrate(cx, cy, theme, big) {
    if (!fx || RM) return;
    if (theme.fx === 'fireworks') { fx.firework(cx, cy, theme.burst[0]); if (big) for (var i = 0; i < 4; i++) setTimeout(function () { fx.firework(innerWidth * (0.2 + R() * 0.6), innerHeight * (0.2 + R() * 0.3), theme.burst[(R() * theme.burst.length) | 0]); }, i * 280); }
    var kind = theme.fx === 'snow' ? 'snow' : theme.fx === 'hearts' ? 'hearts' : theme.fx === 'petals' ? 'petals' : theme.fx === 'fireworks' ? 'stars' : 'confetti';
    fx.burst(cx, cy, theme.burst, kind, big ? (SMALL ? 80 : 120) : 36);
  }

  // ───────────────────────── countdown ─────────────────────────
  var pad = function (n) { return (n < 10 ? '0' : '') + n; };
  function countdown(theme) { // → { text, html }
    var target = theme.target(today), t = now();
    if (!target) return { text: fill(theme.onday), html: '' };
    target = day(target);
    if (!theme.untilEnd && day(t).getTime() >= target.getTime()) return { text: fill(day(t).getTime() === target.getTime() ? theme.onday : (theme.after || theme.onday)), html: '' };
    var ms = target - t, d = Math.floor(ms / 864e5), h = Math.floor(ms % 864e5 / 36e5), m = Math.floor(ms % 36e5 / 6e4), s = Math.floor(ms % 6e4 / 1e3);
    return { text: fill(theme.countdown), short: d ? d + 'd' : pad(h) + ':' + pad(m), html: (d ? '<span>' + d + '<small>days</small></span>' : '') + '<span>' + pad(h) + '<small>hrs</small></span><span>' + pad(m) + '<small>min</small></span><span>' + pad(s) + '<small>sec</small></span>' };
  }
  var ticks = [];
  setInterval(function () { ticks.forEach(function (f) { f(); }); }, 1000);

  // ───────────────────────── top bar (websites) ─────────────────────────
  var bar = null;
  function buildBar(theme) {
    bar = el('div', 'ch-bar'); bar.setAttribute('role', 'region'); bar.setAttribute('aria-label', theme.name);
    var cta = attr('cta-text', ''), href = attr('cta-href', '');
    bar.innerHTML = '<div class="ch-in"><div class="ch-t"><b aria-hidden="true">' + theme.emoji + '</b><span class="ch-msg"></span><span class="ch-cd"></span></div>' +
      (cta && href ? '<a class="ch-btn solid ch-cta"></a>' : '') +
      (on('hunt', 'on') ? '<button class="ch-btn ch-hunt" type="button"></button>' : '') +
      '<button class="ch-ico ch-snd" type="button"></button><button class="ch-ico ch-x" type="button" aria-label="Hide holiday bar for today">✕</button></div>' +
      (theme.garland ? '<div class="ch-garland"></div>' : '');
    if (cta && href) { var a = bar.querySelector('.ch-cta'); a.textContent = cta; a.href = href; }
    document.body.insertBefore(bar, document.body.firstChild);
    var g = bar.querySelector('.ch-garland'); if (g) g.innerHTML = garland(theme.garland, theme.gcols, innerWidth, 34);
    wireControls(bar, theme);
    bar.querySelector('.ch-x').onclick = function () { store.set('ch-bar-hide-' + theme.id + '-' + dayKey, '1'); bar.classList.add('ch-gone'); };
    if (store.get('ch-bar-hide-' + theme.id + '-' + dayKey) === '1') bar.classList.add('ch-gone');
    var tick = function () { var c = countdown(theme); bar.querySelector('.ch-msg').textContent = c.text; bar.querySelector('.ch-cd').innerHTML = c.html; };
    tick(); ticks.push(tick);
  }
  function wireControls(root, theme) {
    var snd = root.querySelector('.ch-snd');
    if (snd) { var set = function () { snd.textContent = soundOn() ? '🔊' : '🔇'; snd.setAttribute('aria-label', soundOn() ? 'Mute holiday sounds' : 'Turn on holiday sounds'); }; set(); snd.onclick = function () { store.set(SOUND_KEY, soundOn() ? 'off' : 'on'); set(); play(); }; }
    var hb = root.querySelector('.ch-hunt'); if (hb) hb.onclick = function () { if (foundCount(theme) < HUNT_TOTAL) spawnHunt(theme, 1, true); toast(hintText(theme)); };
    updateHunt(theme);
  }

  // ───────────────────────── header chip + sheet (apps) ─────────────────────────
  var chip = null, sheet = null;
  function buildChip(theme) {
    var host = document.querySelector(opt('host', '.appbar, header, nav'));
    if (!host || host.querySelector('.ch-chip')) return false;
    chip = el('button', 'ch-chip'); chip.type = 'button'; chip.setAttribute('aria-label', theme.name + ': countdown, hunt and settings');
    chip.innerHTML = '<b aria-hidden="true">' + theme.emoji + '</b><span class="ch-cs"></span>';
    var wrap = host.querySelector('.ch-wrap'), anchor = wrap ? (wrap.closest('a') || wrap) : null;
    if (anchor && anchor.parentNode === host) anchor.insertAdjacentElement('afterend', chip); else host.insertBefore(chip, host.children[1] || null);
    if (theme.garland && getComputedStyle(host).position !== 'static' && !host.querySelector('.ch-hostgar')) { var hg = el('div', 'ch-hostgar', garland(theme.garland, theme.gcols, host.offsetWidth, 20)); host.appendChild(hg); }
    chip.onclick = function () { openSheet(theme); };
    var tick = function () { if (!chip.isConnected) return; var c = countdown(theme); chip.querySelector('.ch-cs').textContent = c.short || ''; };
    tick(); ticks.push(tick);
    return true;
  }
  function openSheet(theme) {
    if (!sheet) {
      sheet = el('div', 'ch-sheet'); sheet.setAttribute('role', 'dialog'); sheet.setAttribute('aria-label', theme.name);
      sheet.innerHTML = '<div class="in"><h4><span aria-hidden="true">' + theme.emoji + '</span><span class="ch-msg"></span><button class="ch-ico ch-close" type="button" aria-label="Close">✕</button></h4>' +
        '<div class="ch-cd"></div>' +
        (on('hunt', 'on') ? '<div><div class="ch-hl" style="margin-bottom:6px"></div><div class="ch-prog">' + new Array(HUNT_TOTAL + 1).join('<i></i>') + '</div></div>' : '') +
        '<div class="ch-row">' + (on('hunt', 'on') ? '<button class="ch-btn solid ch-hunt" type="button"></button>' : '') + '<button class="ch-btn ch-party" type="button">' + theme.emoji + ' Celebrate</button><button class="ch-btn ch-sndtxt" type="button"></button><button class="ch-btn ch-off" type="button">Turn off effects</button></div>' +
        '<div class="by">Holiday effects by WebCrest</div></div>';
      document.body.appendChild(sheet);
      sheet.querySelector('.ch-close').onclick = closeSheet;
      sheet.querySelector('.ch-party').onclick = function () { var r = sheet.getBoundingClientRect(); celebrate(r.left + r.width / 2, r.top, theme, true); play(); };
      var st = sheet.querySelector('.ch-sndtxt'), setS = function () { st.textContent = soundOn() ? '🔊 Sound on' : '🔇 Sound off'; }; setS();
      st.onclick = function () { store.set(SOUND_KEY, soundOn() ? 'off' : 'on'); setS(); play(); };
      sheet.querySelector('.ch-off').onclick = function () { store.set(OFF_KEY, 'off'); closeSheet(); toast('Holiday effects are off. Turn them back on in your settings.'); setTimeout(teardown, 600); };
      var hb = sheet.querySelector('.ch-hunt'); if (hb) hb.onclick = function () { if (foundCount(theme) < HUNT_TOTAL) { spawnHunt(theme, 1, true); closeSheet(); } toast(hintText(theme)); };
      var tick = function () { if (!sheet) return; var c = countdown(theme); sheet.querySelector('.ch-msg').textContent = c.text; sheet.querySelector('.ch-cd').innerHTML = c.html; };
      tick(); ticks.push(tick);
      document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeSheet(); });
    }
    updateHunt(theme);
    sheet.classList.add('on'); sheet.querySelector('.ch-close').focus({ preventScroll: true });
  }
  function closeSheet() { if (sheet) sheet.classList.remove('on'); }

  // ───────────────────────── hidden-item hunt ─────────────────────────
  var huntLayer = null;
  function huntKey(theme) { return 'ch-hunt-' + theme.id + '-' + dayKey; }
  function foundCount(theme) { return Math.min(HUNT_TOTAL, +(store.get(huntKey(theme)) || 0)); }
  function single(theme) { return theme.hunt.replace(/s$/, ''); }
  function hintText(theme) { return foundCount(theme) >= HUNT_TOTAL ? 'You found all ' + HUNT_TOTAL + ' ' + theme.hunt + ' today! New ones hide tomorrow 🎉' : huntAvoid.test(location.pathname) ? 'No ' + theme.hunt + ' on this page. Try another page 👀' : 'A ' + single(theme) + ' just appeared on this page. Look around! 👀'; }
  function updateHunt(theme) {
    var n = foundCount(theme), txt = (n >= HUNT_TOTAL ? '🏆 ' : '🔎 ') + n + '/' + HUNT_TOTAL + ' ' + theme.hunt;
    document.querySelectorAll('.ch-hunt').forEach(function (b) { b.textContent = n >= HUNT_TOTAL ? '🏆 All ' + theme.hunt + ' found' : (b.closest('.ch-sheet') ? '👀 Show me one' : txt); });
    document.querySelectorAll('.ch-hl').forEach(function (h) { h.textContent = n >= HUNT_TOTAL ? 'Hunt complete! ' + theme.emoji : 'Hidden ' + theme.hunt + ' found today: ' + n + ' of ' + HUNT_TOTAL; });
    document.querySelectorAll('.ch-prog i').forEach(function (i, k) { i.classList.toggle('f', k < n); });
  }
  function spawnHunt(theme, n, nearView) {
    if (!on('hunt', 'on') || foundCount(theme) >= HUNT_TOTAL || huntAvoid.test(location.pathname)) return;
    if (!huntLayer || !huntLayer.isConnected) { huntLayer = el('div', 'ch-hunt-layer'); document.body.appendChild(huntLayer); }
    if (huntLayer.children.length >= 2) return;
    var docH = Math.max(document.documentElement.scrollHeight, innerHeight);
    // The layer clips items at the screen edge (so a peeking gift never widens the page on phones).
    huntLayer.style.height = docH + 'px';
    for (var i = 0; i < n; i++) {
      var btn = el('button', 'ch-find', theme.huntIcon((R() * 4) | 0)); btn.type = 'button'; btn.setAttribute('aria-label', 'Hidden ' + single(theme) + '. Tap to collect');
      // edges only (left 1–5% or right 89–94%) so items never sit on buttons or amounts; never under the header or tab bar
      var y = nearView ? scrollY + innerHeight * (0.3 + R() * 0.4) : 160 + R() * Math.max(200, docH - 380);
      var leftSide = R() < 0.5; if (innerWidth < 700) { btn.classList.add(leftSide ? 'peek-l' : 'peek-r'); } else btn.style.left = (leftSide ? 1 + R() * 3 : 92 + R() * 3) + '%'; btn.style.top = Math.round(y) + 'px';
      btn.addEventListener('click', function (e) {
        e.stopPropagation(); var me = e.currentTarget; if (me.classList.contains('got')) return;
        me.classList.add('got'); setTimeout(function () { me.remove(); }, 600);
        var c = Math.min(HUNT_TOTAL, foundCount(theme) + 1); store.set(huntKey(theme), String(c)); updateHunt(theme);
        var r = me.getBoundingClientRect(); celebrate(r.left + r.width / 2, r.top + r.height / 2, theme);
        emit('crestholiday:found', { theme: theme.id, count: c, total: HUNT_TOTAL });
        if (c >= HUNT_TOTAL) { play('win'); win(theme); emit('crestholiday:complete', { theme: theme.id, brand: brand.name }); }
        else { play('find'); toast('Nice! ' + c + ' of ' + HUNT_TOTAL + ' ' + theme.hunt + ' found ' + theme.emoji); }
      });
      huntLayer.appendChild(btn);
    }
  }
  function clearHunt() { if (huntLayer) huntLayer.innerHTML = ''; }
  var tt = null;
  function toast(text) {
    var t = document.querySelector('.ch-toast'); if (!t) { t = el('div', 'ch-toast'); t.setAttribute('role', 'status'); document.body.appendChild(t); }
    t.textContent = text; requestAnimationFrame(function () { t.classList.add('on'); }); clearTimeout(tt); tt = setTimeout(function () { t.classList.remove('on'); }, 3400);
  }
  function win(theme) {
    celebrate(innerWidth / 2, innerHeight * 0.45, theme, true);
    var w = el('div', 'ch-win'); w.setAttribute('role', 'dialog'); w.setAttribute('aria-modal', 'true');
    w.innerHTML = '<div class="card"><div class="body"><div class="big" aria-hidden="true">' + theme.emoji + '</div><h3></h3><p></p><button class="ch-btn solid" type="button">Yay!</button><div class="by">Holiday effects by WebCrest</div></div></div>';
    w.querySelector('h3').textContent = 'You found all ' + HUNT_TOTAL + ' ' + theme.hunt + '!';
    w.querySelector('p').textContent = fill(theme.onday) + ' Thanks for being part of ' + brand.name + '. New ' + theme.hunt + ' hide again tomorrow.';
    document.body.appendChild(w); requestAnimationFrame(function () { w.classList.add('on'); });
    var close = function () { w.classList.remove('on'); setTimeout(function () { w.remove(); }, 400); };
    w.querySelector('button').onclick = close; w.addEventListener('click', function (e) { if (e.target === w) close(); }); w.querySelector('button').focus();
  }

  // ───────────────────────── pointer trail ─────────────────────────
  function trail(theme) {
    if (!FINE || RM || !on('trail', 'on') || !theme.trail) return;
    var last = 0, cols = theme.trail === 'snow' ? ['#ffffff', '#dbeafe'] : theme.trail === 'gold' ? ['#E3A72F', '#FFD54F', '#ffffff'] : theme.burst;
    addEventListener('pointermove', function (e) { if (!fx) return; var t = performance.now(); if (t - last < 45) return; last = t; fx.trail(e.clientX, e.clientY, theme.trail, cols); }, { passive: true });
  }

  // ───────────────────────── boot / teardown ─────────────────────────
  var mo = null;
  function scan() { var sel = attr('selector', brand.selector); document.querySelectorAll(sel).forEach(function (n) { if (n.tagName === 'IMG' || n.hasAttribute('data-holiday-logo')) decorate(n); }); }
  function teardown() {
    if (mo) mo.disconnect(); ticks.length = 0;
    document.querySelectorAll('.ch-wrap').forEach(function (w) { var img = w.querySelector('img,[data-holiday-logo]'); if (img) w.parentNode.insertBefore(img, w); w.remove(); });
    ['.ch-bar', '.ch-chip', '.ch-hostgar', '.ch-sheet', '.ch-hunt-layer', '.ch-fx'].forEach(function (s) { document.querySelectorAll(s).forEach(function (n) { n.remove(); }); });
    var root = document.documentElement; if (current) root.classList.remove('holiday-' + current.id); root.removeAttribute('data-holiday');
    fx = null; current = null;
  }
  function start() {
    if (!document.getElementById('ch-style')) { var st = el('style'); st.id = 'ch-style'; st.textContent = CSS; document.head.appendChild(st); }
    if (store.get(OFF_KEY) === 'off' && !/[?&]holiday=/.test(location.search)) return;
    current = activeTheme(); if (!current) return;
    var root = document.documentElement; root.setAttribute('data-holiday', current.id); root.classList.add('holiday-' + current.id);
    root.style.setProperty('--ch-bar', current.bar); root.style.setProperty('--ch-ink', current.ink); root.style.setProperty('--ch-s1', current.stripe[0]); root.style.setProperty('--ch-s2', current.stripe[1]);
    if (on('accent', 'on')) { root.style.setProperty('--holiday-accent', current.accent); root.style.setProperty('--holiday-accent-2', current.accent2); }
    fx = FX();
    scan();
    var mode = opt('bar', 'top');
    if (mode === 'top') buildBar(current);
    var chipTry = function () { if (mode === 'chip' && (!chip || !chip.isConnected)) buildChip(current); };
    chipTry();
    ensureHero(current);
    var pending = false, lastPath = location.pathname + location.hash;
    mo = new MutationObserver(function () {
      if (pending || !current) return; pending = true;
      requestAnimationFrame(function () {
        pending = false; if (!current) return; scan(); chipTry(); ensureHero(current);
        var p = location.pathname + location.hash;
        if (p !== lastPath) { lastPath = p; clearHunt(); closeSheet(); if (R() < 0.7) setTimeout(function () { if (current) spawnHunt(current, 1); }, 1200); }
      });
    });
    mo.observe(document.body, { childList: true, subtree: true });
    if (on('effects', 'on') && !RM) { var k = 'ch-fx-' + current.id, seen = false; try { seen = !!sessionStorage.getItem(k); sessionStorage.setItem(k, '1'); } catch (e) {} fx.ambient(current.fx === 'snow' ? 'xmas' : current.fx, current.burst, current.fx === 'snow' ? 1e12 : (seen ? 0 : 6000)); }
    setTimeout(function () { if (current) spawnHunt(current, 2); }, 1600);
    trail(current);
    if (on('greeting', 'on')) { var gk = 'ch-greet-' + current.id + '-' + dayKey, seenG = false; try { seenG = !!sessionStorage.getItem(gk); sessionStorage.setItem(gk, '1'); } catch (e) {} if (!seenG) setTimeout(function () { if (current) toast(fill(current.greet)); }, 1500); }
    emit('crestholiday:start', { theme: current.id, brand: brand.name });
  }
  window.CrestHolidays = {
    themes: THEMES, brands: BRANDS, art: ART, garland: garland, active: activeTheme, decorate: decorate, current: function () { return current; }, play: play,
    // For a settings switch: CrestHolidays.setEnabled(false) turns everything off now and on later visits.
    setEnabled: function (v) { store.set(OFF_KEY, v ? 'on' : 'off'); if (!v) teardown(); else if (!current) start(); },
    enabled: function () { return store.get(OFF_KEY) !== 'off'; }
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start); else start();
})();
