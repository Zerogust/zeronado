// Suche über alles, Adressen für „Zurück“ im Browser und die Schutz-Pause.

// Suche: Auf „Protokoll“, „Geräte“, „Dienste“ und „Listen“ filtert das Feld die
// Seite, überall sonst zeigt es Treffer zum Auswählen.
const FILTERT = ['log', 'geraete', 'dienste', 'listen'];
const ZIELE = [['aufl', '', 'Auflösung', 'upstream anbieter reserve fallback dnssec'], ['aufl', '', 'Zwischenspeicher', 'cache leeren'], ['netz', '', 'Netzwerk', 'vlan dhcp ipv6 namen heimnetz'], ['netz', '', 'Router einrichten', 'fritzbox speedport telekom omada tp-link unifi asus dns eintragen umleiten abfangen'], ['server', '', 'Server', 'verbund ha ausfall koppeln gemeinsame adresse cluster'], ['benutzer', '', 'Benutzer', 'konten rollen passwort'], ['meld', '', 'Meldungen', 'push ntfy mail wächter wochenbericht'], ['kinder', '', 'Kinderschutz', 'zeit sperre lernen ruhe'], ['gruppen', '', 'Gruppen', ''], ['regeln', '', 'Regeln', 'erlauben blockieren'], ['listen', '', 'Listen', 'blocklisten werbung'], ['dienste', '', 'Dienste', 'streaming apps'], ['listen', 'pflege', 'Listen von der KI pflegen lassen', 'automatisch'],
  ['einst', 'allg', 'Sprache und Aussehen', 'language deutsch english hell dunkel design'], ['einst', 'block', 'Betrugsschutz und blockierte Domains', 'schutz nxdomain'], ['einst', 'jugend', 'Jugendschutz bei Suche und YouTube', 'safesearch'], ['einst', 'log', 'Protokoll einstellen', 'syslog löschen aufbewahren'], ['einst', 'geraete', 'Geräteerkennung', 'router namen'], ['einst', 'ki', 'KI-Anbindung', 'openrouter claude chatgpt ollama openai gemini'], ['einst', 'zugang', 'Zugangsschlüssel und MCP', 'api home assistant'], ['einst', 'weg', 'Schutz unterwegs', 'dot doh handy mobilfunk'], ['einst', 'filter', 'Webfilter', 'proxy https zertifikat'], ['einst', 'sich', 'Sicherung und Import', 'backup pihole adguard'], ['einst', 'verlauf', 'Verlauf der Änderungen', 'rückgängig']];
function treffer() {
  const t = $('#treff'), q = such.trim().toLowerCase();
  if (!q || !S0 || FILTERT.includes(seite)) { t.hidden = true; return; }
  const da = s => !!$(`#nav [data-s="${s}"]`), zeile = (bild, name, art, w) => `<button data-m="treff" data-w="${esc(w)}">${bild}<span class="cut">${esc(name)}</span><small>${art}</small></button>`;
  const l = [
    ...ZIELE.filter(x => da(x[0]) && (x[2].toLowerCase().includes(q) || trT(x[2]).toLowerCase().includes(q) || (' ' + x[3]).includes(' ' + q))).slice(0, 4).map(x => zeile(FI(x[0] == 'einst' ? 'zahn' : 'pfeil', 'var(--grau)'), x[2], 'Seite', 's|' + x[0] + '|' + x[1])),
    ...D.filter(d => (d.name + ' ' + d.ips.join(' ')).toLowerCase().includes(q)).slice(0, 5).map(d => zeile(FI(d.sy, gfarbe(d)), d.name, 'Gerät', 'g|' + d.id)),
    ...(da('dienste') ? S0.dienste.filter(d => dienstPasst(d, q)).sort((a, b) => (a.kategorie == 'Pornografie') - (b.kategorie == 'Pornografie') || rang(a) - rang(b)).slice(0, 4).map(d => zeile(dienstBild(d), d.name, 'Dienst', 'd|' + d.name)) : []),
    ...(da('listen') ? rListen().filter(x => { const n = x.l?.name || x.k.name; return (n + ' ' + trT(n)).toLowerCase().includes(q); }).slice(0, 3).map(x => zeile(FI(...lf(x.id)), x.l?.name || x.k.name, 'Liste', 'l|' + x.id)) : []),
    zeile(FI('list', 'var(--c1)'), `„${such.trim()}“`, 'Im Protokoll suchen', 'p|')
  ];
  t.innerHTML = l.join(''); t.hidden = false;
  const r = $('.suche').getBoundingClientRect(), br = Math.min(Math.max(r.width, 300), innerWidth - 16);
  t.style.width = br + 'px'; t.style.left = Math.max(8, Math.min(r.left, innerWidth - br - 8)) + 'px'; t.style.top = r.bottom + 6 + 'px';
}
function trefferZu(leer) { $('#treff').hidden = true; if (leer) { such = ''; $('#such').value = ''; } }
MK.treff = w => {
  const [art, a, ...r] = w.split('|'), rest = [a, ...r].join('|'), q = such.trim();
  trefferZu(true);
  if (art == 's') { if (a == 'einst') MK.etab(r[0]); else if (r[0]) MK.pfauf(); else geh(a); }
  if (art == 'g') geh('geraete', rest);
  if (art == 'l') geh('listen', rest);
  if (art == 'd') { geh('dienste'); such = rest; $('#such').value = rest; alles(); }
  if (art == 'p') { such = q; $('#such').value = q; filt = 'alle'; geh('log'); }
};
document.addEventListener('keydown', e => {
  const t = $('#treff'); if (t.hidden) return;
  const l = $$('button', t), i = l.indexOf(document.activeElement);
  if (e.key == 'Escape') { e.stopImmediatePropagation(); trefferZu(true); $('#such').focus(); }
  else if (e.key == 'Enter' && e.target.id == 'such') { e.preventDefault(); l[0].click(); }
  else if (e.key == 'ArrowDown') { e.preventDefault(); (l[i + 1] || l[0]).focus(); }
  else if (e.key == 'ArrowUp' && i >= 0) { e.preventDefault(); (l[i - 1] || $('#such')).focus(); }
}, true);
document.addEventListener('pointerdown', e => { if (!e.target.closest('#treff,.suche')) $('#treff').hidden = true; });
document.addEventListener('focusin', e => { if (!e.target.closest('#treff,.suche')) $('#treff').hidden = true; else if (e.target.id == 'such') treffer(); });

// Jede Seite hat eine eigene Adresse. Offene Einzelheiten stehen nur dann mit
// drin, wenn sie sich daraus wieder öffnen lassen.
const wegWahl = (s, w) => s == 'geraete' ? !!ger(w) : s == 'regeln' ? regeln.some(r => r.id == w) : s == 'listen' ? S0.listen.some(l => l.id == w) : s == 'start' && (/^[kq]:/.test(w) || !!ger(w));
let ausWeg = false;
function merkWeg() {
  const w = '#' + seite + (seite == 'einst' ? '/' + einT : '') + (wahl === null ? '' : typeof wahl == 'string' && wegWahl(seite, wahl) ? '/' + enc(wahl) : '/offen');
  if (w != location.hash) history[ausWeg || !location.hash ? 'replaceState' : 'pushState'](null, '', w);
}
function vonWeg(h) {
  let t; try { t = h.slice(1).split('/').map(decodeURIComponent); } catch { return; }
  const s = t.shift(); if (!S0 || $('#app').hidden || !$(`#nav [data-s="${CSS.escape(s)}"]`)) return;
  if (s == 'einst' && ZIELE.some(z => z[0] == s && z[1] == t[0])) { einT = t.shift(); if (einT == 'verlauf') ladeVerlauf(); }
  const w = t[0] && wegWahl(s, t[0]) ? t[0] : null;
  ausWeg = true;
  if (s == 'regeln' && w) { entw = structuredClone(regeln.find(r => r.id == w)); fehler = ''; }
  geh(s, w); ausWeg = false;
}
addEventListener('popstate', () => vonWeg(location.hash));

// Schutz-Pause mit Dauer
const morgens = () => { const d = new Date(); if (d.getHours() >= 6) d.setDate(d.getDate() + 1); d.setHours(6, 0, 0, 0); return Math.ceil((d - Date.now()) / 6e4); };
const pauseText = p => p - Date.now() > 3e10 ? 'bis du ihn einschaltest' : p.toDateString() == new Date().toDateString() ? `bis ${uhr(p)} Uhr` : `bis ${p.toLocaleDateString(LOC, { weekday: 'long' })}, ${uhr(p)} Uhr`;
const pauseWahl = () => `<select class="pausew" data-pausew aria-label="Schutz ausschalten">${optl([['', 'Schutz ausschalten'], ['5', '5 Minuten'], ['30', '30 Minuten'], ['60', '1 Stunde'], ['m', 'Bis morgen früh um 6'], ['-1', 'Bis ich ihn einschalte']], '')}</select>`;
document.addEventListener('change', e => {
  const t = e.target;
  if ('pausew' in t.dataset && t.value) { const m = t.value == 'm' ? morgens() : +t.value; t.blur(); tu(() => api('POST', 'pause', { minuten: m }), 'Schutz ist aus', () => api('POST', 'pause', { minuten: 0 })); }
  else if (t.matches('#haupt select')) t.blur(); // sonst bliebe die Seite stehen, solange die Auswahl den Fokus hat
});