'use strict';
// Sprache der Oberfläche. Geschrieben ist alles auf Deutsch, für andere Sprachen
// übersetzt diese Schicht, was auf dem Bildschirm landet. Das Wörterbuch einer
// Sprache steht in <kürzel>.json: deutscher Text zu Übersetzung. {} steht für einen
// wechselnden Teil, {1} und {2} nennen ihn, wenn sich die Reihenfolge ändert.
// Eine neue Sprache braucht nur diese Datei und eine Zeile in SPRACHEN.
// Fehlt ein Text im Wörterbuch, bleibt er deutsch.

const sprOrt = document.currentScript?.dataset.ort || ''; // die Anfrageseite hat ein eigenes, kleines Wörterbuch
const SPRACHEN = { de: ['Deutsch', 'de-DE'], en: ['English', 'en-GB'] };
const sprWahl = () => { try { return JSON.parse(localStorage.getItem('sprache')) || 'auto'; } catch { return 'auto'; } };
const SPRACHE = SPRACHEN[sprWahl()] ? sprWahl() : (navigator.languages || [navigator.language]).map(x => x.slice(0, 2).toLowerCase()).find(x => SPRACHEN[x]) || 'en';
const LOC = SPRACHEN[SPRACHE][1];
document.documentElement.lang = SPRACHE;

const wortB = new Map(), muster = [], musterK = [], gemerkt = new Map();
let eigenN = new Set(); // Namen, die Leute selbst vergeben haben, bleiben, wie sie sind
const kern = s => s.match(/^([\s,.:;!?()„“"…–-]*)([^]*?)([\s,.:;!?()„“"…–-]*)$/);

function lerne(j) {
  for (const [k, v] of Object.entries(j)) {
    if (!k.includes('{}')) { wortB.set(k, v); const a = kern(k)[2], b = kern(v)[2]; if (a && b && a != k && !wortB.has(a)) wortB.set(a, b); continue; }
    const re = new RegExp('^' + k.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replaceAll('{}', '([^]+?)') + '$');
    (/\s/.test(k) ? muster : musterK).push({ re, v, n: k.replaceAll('{}', '').length });
  }
  for (const m of [muster, musterK]) m.sort((a, b) => b.n - a.n);
}
// Zerlegt nur, was als Ganzes nicht bekannt ist: erst Sätze, dann Aufzählungen.
const TRENNER = [[/(?<=[.!?…])\s+(?=[„(]?[A-ZÄÖÜ\d])/, ' '], [/;\s+/, '; '], [/,\s+/, ', '], [/:\s+/, ': '], [/\s+und\s+/, ' and ']];
const MENGE = /^(Anfragen?|Geräte?|Domains?|Regeln?|Listen?|Gruppen?|Netze?|Meldung(en)?|Eintr[aä]ge?|Sekunden?|Minuten?|Stunden?|Tage?)$/; // steht mitten im Satz klein
function uebersetze(s, tief = 0) {
  if (!/\p{L}/u.test(s) || eigenN.has(s)) return s;
  const w = wortB.get(s); if (w !== undefined) return w;
  if (tief > 7) return s;
  for (const { re, v } of /\s/.test(s) ? muster : musterK) {
    const m = s.match(re); if (!m) continue;
    let i = 0; const t = m.slice(1).map(x => uebersetze(x, tief + 1));
    return v.replace(/\{(\d?)\}/g, (_, n, ort) => { const j = n ? n - 1 : i++, x = t[j] ?? ''; return ort && MENGE.test(m[j + 1]) ? x.toLowerCase() : x; });
  }
  const zm = s.match(/^([\d.,]+)\s+(\p{L}.*)$/u); // „3 Geräte“
  if (zm) { const x = uebersetze(zm[2], tief + 1); if (x != zm[2]) return zm[1] + ' ' + (/^\p{Lu}\p{Ll}/u.test(x) ? x[0].toLowerCase() + x.slice(1) : x); }
  const [, a, b, c] = kern(s); if (b && b != s) { const x = uebersetze(b, tief + 1); if (x != b) return a + x + c; }
  for (const [re, z] of TRENNER) { const l = s.split(re); if (l.length > 1) { const x = l.map(y => uebersetze(y, tief + 1)); if (x.some((y, i) => y != l[i]) || z == ' and ' && s.length < 80) return x.join(z); } }
  window.sprFehlt?.add(s); // zum Übersetzen: „sprFehlt = new Set()“ in der Konsole sammelt fehlende Texte
  return s;
}
function trT(t) {
  if (SPRACHE == 'de' || !wortB.size) return t;
  const g = gemerkt.get(t); if (g !== undefined) return g;
  const s = t.trim().replace(/\s+/g, ' '), u = s && uebersetze(s).replace(/„([^“”]*)[“”]/g, '“$1”'), x = !s || u == s ? t : t.match(/^\s*/)[0] + u + t.match(/\s*$/)[0];
  if (gemerkt.size > 6000) gemerkt.clear();
  gemerkt.set(t, x); return x;
}

const SPRATTR = ['placeholder', 'aria-label', 'title', 'data-sicher'], SPRNIE = 'pre,code,textarea,script,style,[translate=no],.kiu,.kia p,.erk p';
function trBaum(e) {
  if (e.nodeType == 3) { if (!e.parentElement?.closest(SPRNIE)) { const x = trT(e.data); if (x != e.data) e.data = x; } return; }
  if (e.nodeType != 1) return;
  const zu = !!e.closest(SPRNIE), l = document.createTreeWalker(e, 5);
  for (let n = e; n; n = l.nextNode()) {
    if (n.nodeType == 1) for (const a of SPRATTR) { const v = n.getAttribute(a); if (v) { const x = trT(v); if (x != v) n.setAttribute(a, x); } }
    else if (!zu && !n.parentElement.closest(SPRNIE)) { const x = trT(n.data); if (x != n.data) n.data = x; }
  }
}
const sprSicht = new MutationObserver(l => {
  for (const m of l) if (m.type == 'childList') m.addedNodes.forEach(trBaum); else if (m.type == 'attributes') { const v = m.target.getAttribute(m.attributeName), x = v && trT(v); if (x != v) m.target.setAttribute(m.attributeName, x); } else trBaum(m.target);
  sprSicht.takeRecords(); // die eigenen Änderungen nicht noch einmal ansehen
});
// Die Oberfläche startet erst, wenn das Wörterbuch da ist. Fehlt es, startet sie auf Deutsch.
const sprBereit = SPRACHE == 'de' ? Promise.resolve() : fetch(sprOrt + SPRACHE + '.json').then(r => r.json()).then(j => {
  lerne(j); trBaum(document.body); document.title = trT(document.title);
  sprSicht.observe(document.body, { childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: SPRATTR });
}).catch(() => { });
const sprSetze = w => { try { localStorage.setItem('sprache', JSON.stringify(w)); } catch { /* gesperrt */ } location.reload(); };
const sprKnoepfe = () => `<div class="spw" role="group" aria-label="Sprache">${Object.entries(SPRACHEN).map(([k, x]) => `<button type="button" data-spr="${k}" lang="${k}" translate="no" aria-pressed="${k == SPRACHE}">${x[0]}</button>`).join('')}</div>`;
document.addEventListener('click', e => { const b = e.target.closest('[data-spr]'); if (b && b.dataset.spr != sprWahl()) sprSetze(b.dataset.spr); });