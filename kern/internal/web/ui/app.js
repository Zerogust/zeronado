'use strict';
// Oberfläche nach Entwurf 5. Was jemand darf, entscheidet immer der Server.
// Hier wird nur ausgeblendet, was ohnehin abgelehnt würde.
// Alles, was aus dem Netz kommt (Namen, Domains, Gründe), läuft durch esc().

const $ = (s, e = document) => e.querySelector(s), $$ = (s, e = document) => [...e.querySelectorAll(s)];
const z = n => Number(n).toLocaleString(LOC), pz = (a, b) => b ? Math.round(a / b * 100) + ' %' : '0 %';
const esc = t => String(t ?? '').replace(/[&<>"']/g, c => '&#' + c.charCodeAt(0) + ';');
const und = a => a.length < 2 ? a.join('') : a.slice(0, -1).join(', ') + ' und ' + a.at(-1);
const gross = s => s.replace(/^./, c => c.toUpperCase());
const zeitp = s => { const d = new Date(s); return d.getFullYear() > 2000 ? d : null; };
const uhr = d => d.toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' });
const laeuft = s => { const d = zeitp(s); return d && d > Date.now() ? d : null; };
const wann1 = d => {
  const h = new Date(), g = new Date(h - 864e5);
  if (d.toDateString() == h.toDateString()) return 'heute um ' + uhr(d) + ' Uhr';
  if (d.toDateString() == g.toDateString()) return 'gestern um ' + uhr(d) + ' Uhr';
  return 'am ' + d.toLocaleDateString(LOC) + ' um ' + uhr(d) + ' Uhr';
};
const merk = { lies(k, v) { try { return JSON.parse(localStorage.getItem(k)) ?? v; } catch { return v; } }, setze(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* gesperrt */ } } };

// Aussehen, gilt für dieses Gerät
const STILE = { kompakt: ['Kompakt', 'Schwarz oder weiß, viel auf einen Blick'], kacheln: ['Kacheln', 'Jedes Thema auf seiner eigenen Fläche'], farbig: ['Farbig', 'Große Zahlen, runde Formen'], klar: ['Klar', 'Eine ruhige Fläche ohne einzelne Kacheln'] };
const stil = () => STILE[merk.lies('stil', 'kompakt')] ? merk.lies('stil', 'kompakt') : 'kompakt';
const stilSetze = s => { merk.setze('stil', s); document.documentElement.dataset.stil = s; };
document.documentElement.dataset.stil = stil();
const sprListe = () => optl([['auto', 'Wie der Browser'], ...Object.entries(SPRACHEN).map(([k, x]) => [k, x[0]])], sprWahl()), dunListe = () => { const d = merk.lies('dunkel', true); return optl([['auto', 'Wie das Gerät'], ['hell', 'Hell'], ['dunkel', 'Dunkel']], d == 'auto' ? d : d ? 'dunkel' : 'hell'); };
const anzeigeTeil = () => `<h2>Anzeige</h2>${ez('Sprache', SPRACHE == 'en' ? '' : '<span lang="en">Language</span>', `<select class="feld kurz" id="sprw" aria-label="Sprache">${sprListe()}</select>`)}${ez('Hell oder dunkel', 'Der Mond oben rechts schaltet es auch um.', `<select class="feld kurz" id="dunw" aria-label="Hell oder dunkel">${dunListe()}</select>`)}${stilTeil()}`;
const sprTeil = () => `<label class="lab" style="margin-top:28px">Sprache<select class="feld" id="sprw">${sprListe()}</select></label>`;
const stilTeil = () => `<div class="ab" style="margin-top:28px"><h3>Aussehen auf diesem Gerät</h3><div class="rolle" role="radiogroup" aria-label="Aussehen">${Object.entries(STILE).map(([k, x]) => `<button type="button" role="radio" data-m="stil" data-w="${k}" aria-checked="${k == stil()}"><span class="ra"></span><span><b>${x[0]}</b><small>${x[1]}</small></span></button>`).join('')}</div></div>`;

// Farben und Symbole
const KATS = { 'Werbung und Tracking': 'megafon', Streaming: 'tv', 'Social Media': 'leute', Messenger: 'chat', Spiele: 'game', KI: 'spark', Einkaufen: 'korb', Dating: 'herz', 'Glücksspiel': 'wuerfel', Pornografie: 'stop', Nachrichten: 'list', Lernen: 'schule', 'Banken und Bezahlen': 'geld', 'Smart Home': 'bulb', Fernwartung: 'karte', 'Cloud-Speicher': 'wolke', Entwicklung: 'code', 'Kryptowährungen': 'geld', 'VPN und Privatsphäre': 'schloss', 'Proxy und Tor': 'globe', 'Fremdes DNS': 'server', Foren: 'chat', Software: 'laptop' };
const KH = { Streaming: 28, 'Social Media': 350, Messenger: 155, Spiele: 305, KI: 280, Einkaufen: 52, 'Glücksspiel': 85, Pornografie: 12, Dating: 335, Nachrichten: 225, Lernen: 130, 'Banken und Bezahlen': 175, 'Smart Home': 70, Fernwartung: 250, 'Cloud-Speicher': 235, Entwicklung: 265, 'Kryptowährungen': 95, 'VPN und Privatsphäre': 190, 'Proxy und Tor': 40, 'Fremdes DNS': 145, Foren: 325, Software: 210, 'Werbung und Tracking': 200 };
KATS['Nicht jugendfrei'] = 'stop'; KH['Nicht jugendfrei'] = 12; // früherer Name von „Pornografie“, steht noch in alten Zahlen
const kf = k => KH[k] === undefined ? 'oklch(var(--kl) .025 255)' : `oklch(var(--kl) .145 ${KH[k]})`;
const FI = (n, c) => `<span class="fi" style="--f:${c}">${I(n)}</span>`, FT = (n, c) => `<span class="sy f" style="--f:${c}">${I(n)}</span>`;
const LF = { werbung: ['megafon', 'var(--data)'], telemetrie: ['bulb', 'oklch(var(--kl) .145 85)'], streng: ['shield', kf('Spiele')], schad: ['kaefer', kf('Pornografie')], umgehung: ['globe', kf('Messenger')] };
const lf = id => LF[id] || ['list', 'var(--c1)'];
const GERAETE = ['laptop', 'phone', 'tablet', 'tv', 'game', 'bulb', 'temp', 'robo', 'bell', 'cam', 'print', 'disk', 'server', 'globe'];
const GNAME = { laptop: 'Computer', phone: 'Handy', tablet: 'Tablet', tv: 'Fernseher', game: 'Konsole', bulb: 'Licht', temp: 'Heizung', robo: 'Saugroboter', bell: 'Klingel', cam: 'Kamera', print: 'Drucker', disk: 'Speicher', server: 'Server', globe: 'Anderes' };
const ART = [['b', 'Blockiert', 'var(--data)'], ['c', 'Zwischenspeicher', 'var(--c1)'], ['s', 'Selbst aufgelöst', 'var(--c2)'], ['o', 'Über Anbieter', 'var(--c3)']];
const FELD = { geraete: 'Aktivste Geräte', blockiert: 'Am häufigsten blockiert', gefragt: 'Am häufigsten gefragt', grund: 'Warum blockiert', womit: 'Kategorien', ablauf: 'Tagesablauf', typen: 'Anfragetypen', gruppen: 'Gruppen', dns: 'DNS-Server' };
const ROLLEN = { admin: ['Admin', 'Darf alles einstellen.'], eltern: ['Eltern', 'Regeln, Zeiten und Freigaben für zugewiesene Gruppen.'], mitglied: ['Mitglied', 'Sieht eigene Geräte und kann Freigaben anfragen.'], gast: ['Gast', 'Sieht nur, ob der Schutz läuft.'] };
const WEG = { blockiert: ['Nicht weitergeleitet', 'Das Gerät bekommt keine Adresse'], zwischenspeicher: ['Aus dem Zwischenspeicher beantwortet', ''], selbst: ['Selbst aufgelöst', 'Ohne fremden DNS-Anbieter'], reserve: ['Über die Reserve beantwortet', 'Das eigene Auflösen hat nicht geklappt'], anbieter: ['Vom Anbieter beantwortet', 'Ein fremder DNS-Anbieter kennt diese Anfrage'], eigen: ['Nach deinen Einstellungen beantwortet', 'Eigener Name, Weiterleitung oder Jugendschutz'] };
const MODI = ['selbst', 'anbieter', 'selbst+reserve'];

// Zustand
let S0 = null, heute = null, stat = null, D = [], G = {}, GF = {}, NETZ = {}, KAT = {}, DN = {}, regeln = [];
let seite = 'start', wahl = null, zeit = 1, grp = 'alle', filt = 'alle', such = '', sicht = 'antwort', hellK = null, anp = false;
let felder = new Set(merk.lies('felder', Object.keys(FELD))), liveAn = !matchMedia('(prefers-reduced-motion:reduce)').matches;
if (!merk.lies('feldDns', false)) { felder.add('dns'); merk.setze('felder', [...felder]); merk.setze('feldDns', true); } // kam später dazu
let L = [], LV = [], entw = null, form = false, fehler = '', prG = '', prD = '', prE = '', grund = {}, tm, lauf = 0;
const rolle = () => S0.ich.rolle, admin = () => rolle() == 'admin', darfRegeln = () => admin() || rolle() == 'eltern', gast = () => rolle() == 'gast', mitglied = () => rolle() == 'mitglied';
const zahlw = (n, e, m) => z(n) + ' ' + (n == 1 ? e : m);

// Verbindung zum Server
async function api(m, p, b, frist) {
  let r, j = null;
  try { r = await fetch('api/' + p, { method: m, headers: { 'Accept-Language': SPRACHE, ...(b ? { 'Content-Type': 'application/json' } : {}) }, body: b ? JSON.stringify(b) : undefined, signal: frist ? AbortSignal.timeout(frist) : undefined }); } catch { throw new Error('Der Server ist nicht erreichbar.'); }
  try { j = await r.json(); } catch { /* keine Antwort im erwarteten Format */ }
  if (r.status == 401 && p != 'anmelden') { tor('anmelden'); throw new Error(''); }
  if (!r.ok) throw new Error(j?.fehler?.replace(/\n/g, '. ') || 'Der Server hat einen Fehler gemeldet.');
  return j;
}
async function lade() {
  const nr = ++lauf, s = await api('GET', 'stand');
  let h = { geraete: {}, domains: {}, verschieden: {} }, st = h;
  if (s.ich.rolle != 'gast') {
    [h, st] = await Promise.all([api('GET', 'statistik?tage=1'), zeit == 1 ? null : api('GET', 'statistik?tage=' + zeit)]);
    st ??= h;
  }
  if (nr != lauf) return; // eine neuere Abfrage ist schon unterwegs
  S0 = s; heute = h; stat = st; baue();
}
async function ladeLog() {
  const p = String(logParam({ tag: logTag })), l = await api('GET', 'protokoll?' + p);
  if (p != logParam({ tag: logTag })) return; // inzwischen anders gefiltert
  L = l; // die Auswahl kann inzwischen aus der Liste gerutscht sein
  if (seite == 'log' && wahl !== null && wahl != 'konto' && !L.some(x => x.nr == wahl)) wahl = null;
}
function baue() {
  G = { alle: 'Alle' }; GF = {}; NETZ = {};
  const fest = { kinder: 'var(--g1)', smart: 'var(--g2)', arbeit: 'var(--g3)', gast: 'var(--g4)' };
  (S0.gruppen || []).forEach((g, i) => { G[g.id] = g.name; GF[g.id] = fest[g.id] || `oklch(var(--kl) .14 ${(i * 67 + 130) % 360})`; });
  (S0.netze || []).forEach(n => NETZ[n.id] = [n.name, n.bereich]);
  const mit = { kinder: 'Kinder', smart: 'Smart Home', arbeit: 'Arbeit', gast: 'Gäste' };
  eigenN = new Set([...(S0.gruppen || []).filter(g => mit[g.id] != g.name), ...(S0.netze || []), ...(S0.geraete || []), ...(S0.benutzer || []), ...(S0.schluessel || []), ...(S0.kinder?.zeiten || []), S0.ich].map(x => x.name).filter(x => x != 'Dieser Server' && !(S0.gruppen || []).some(g => g.name == x && mit[g.id] == x)));
  KAT = {}; DN = {};
  [heute, stat].forEach(x => Object.entries(x.domains).forEach(([d, k]) => { KAT[d] = k[0]; if (k[1]) DN[d] = k[1]; }));
  D = (S0.geraete || []).map(d => {
    const s = heute.geraete[d.id], a = s?.a || [], h = [...Array(24)].map((_, i) => a[i]?.w || [0, 0, 0, 0, 0]);
    const hb = h.map(w => w[0]), hn = h.map(w => w[1] + w[2] + w[3] + w[4]), b = hb.reduce((x, y) => x + y, 0), kat = {};
    a.forEach(x => Object.entries(x.k || {}).forEach(([k, n]) => kat[k] = (kat[k] || 0) + n));
    return { ...d, g: d.gruppe, sy: P[d.symbol] ? d.symbol : 'laptop', hb, hn, b, n: b + hn.reduce((x, y) => x + y, 0), q: s?.d || [], kat, pause: laeuft(d.pause_bis) };
  });
  regeln = (S0.regeln || []).map(r => ({ id: r.id, tat: r.erlauben ? 'e' : 'b', art: r.domain ? 'dom' : 'kat', kat: r.kategorien || [], dienst: r.dienste || [], dom: r.domain || '', wer: r.fuer, von: r.von || '', bis: r.bis || '', tage: r.tage || [], an: r.an, aend: r.aenderbar, andere: r.andere }));
  if (grp != 'alle' && !G[grp]) grp = 'alle';
  if (!D.some(d => d.id == prG)) prG = (D.find(d => !d.neu) || D[0])?.id || '';
}
const roh = r => ({ id: r.id || '', erlauben: r.tat == 'e', kategorien: r.art == 'kat' ? r.kat : [], dienste: r.art == 'kat' ? r.dienst : [], domain: r.art == 'dom' ? r.dom : '', fuer: r.wer, von: r.von, bis: r.bis, tage: r.tage || [], an: r.an });
const ger = id => D.find(d => d.id == id), gname = id => ger(id)?.name || (id == 'sonstige' ? 'Weitere Geräte' : /^[\da-f:.]+$/.test(id) ? id : 'Entferntes Gerät'), gfarbe = d => GF[d?.g] || 'var(--grau)';
const frei = q => (S0.frei || []).find(f => (q == f.domain || q.endsWith('.' + f.domain)) && (!zeitp(f.bis) || laeuft(f.bis)));

// Eine Änderung schicken, neu laden, zeichnen und bestätigen
async function tu(f, text, zur) {
  try { await f(); await lade(); if (seite == 'log') await ladeLog(); alles(); if (text) sag(text, zur); return true; } catch (e) { if (e.message) schlecht(e.message); return false; }
}

// Auswertung für Zeitraum und Gruppe
function rechne() {
  const N = zeit == 1 ? 24 : zeit, st = new Date().getHours(), dm = {}, typ = {}, gr = {}, ge = [];
  const k = [...Array(N)].map((_, i) => {
    const t = new Date(); t.setDate(t.getDate() - (N - 1 - i));
    return { b: 0, c: 0, s: 0, o: 0, g: {}, kat: {}, ms: 0, n: 0, zu: zeit == 1 && i > st, l: zeit == 1 ? i + ' Uhr' : t.toLocaleDateString(LOC, zeit == 7 ? { weekday: 'short', day: 'numeric' } : { day: 'numeric', month: 'numeric' }) };
  });
  Object.entries(stat.geraete).forEach(([id, s]) => {
    const d = ger(id) || { id, name: gname(id), sy: 'laptop', g: '', weg: true };
    if (grp != 'alle' && d.g != grp) return;
    let n = 0, b = 0; const kat = {};
    s.a.forEach((a, i) => {
      if (!k[i]) return; // gerade auf einen anderen Zeitraum gewechselt, die Zahlen dazu laden noch
      const x = k[i], w = a.w, m = w[0] + w[1] + w[2] + w[3] + w[4];
      x.b += w[0]; x.c += w[1]; x.s += w[2]; x.o += w[3] + w[4]; x.ms += a.ms; x.n += m; x.g[d.g] = (x.g[d.g] || 0) + m; n += m; b += w[0];
      Object.entries(a.k || {}).forEach(([q, c]) => { x.kat[q] = (x.kat[q] || 0) + c; kat[q] = (kat[q] || 0) + c; });
    });
    s.d.forEach(([q, c, y]) => { const e = dm[q] ??= [0, 0]; e[0] += c; e[1] += y; });
    Object.entries(s.t).forEach(([q, c]) => typ[q] = (typ[q] || 0) + c);
    Object.entries(s.g).forEach(([q, c]) => gr[q] = (gr[q] || 0) + c);
    ge.push({ d, n, b, kat, q: s.d });
  });
  const S2 = q => k.reduce((a, x) => a + x[q], 0), kat = {};
  k.forEach(x => Object.entries(x.kat).forEach(([q, n]) => kat[q] = (kat[q] || 0) + n));
  const ord = o => Object.entries(o).filter(x => x[1]).sort((a, b) => b[1] - a[1]);
  return { k, ge: ge.sort((a, b) => b.n - a.n), b: S2('b'), c: S2('c'), s: S2('s'), o: S2('o'), n: S2('n'), ms: S2('ms'), dm: Object.entries(dm).map(([q, x]) => ({ q, n: x[0], b: x[1] })), typ: ord(typ), gr: ord(gr), kat: ord(kat), verschieden: stat.verschieden[grp] || 0 };
}
const mix = (kat, b, n) => {
  const l = Object.entries(kat).map(([k, x]) => [k, x, kf(k)]), rest = n - b - l.reduce((a, x) => a + x[1], 0);
  if (b) l.push(['Blockiert', b, 'var(--data)']);
  l.sort((x, y) => y[1] - x[1]);
  if (rest > 0) l.push(['Andere', rest, 'var(--grau)']);
  return l;
};
const stapel = m => m.map(x => `<s style="--f:${x[2]};flex:${x[1]}"></s>`).join('');

// Regeln in Worten
const wname = w => w == 'alle' ? 'alle Geräte' : w[0] == 'd' ? gname(w.slice(2)) : w[0] == 'g' ? 'Gruppe ' + (G[w.slice(2)] || '?') : NETZ[w.slice(2)]?.[0] || 'Netz';
const werText = r => esc(und([...r.wer.map(wname), ...(r.andere ? ['weitere'] : [])]));
const wasL = r => [...r.kat, ...r.dienst], was = r => { if (r.art != 'kat') return r.dom; const l = wasL(r); return l.length > 4 ? l.slice(0, 3).join(', ') + ' und ' + (l.length - 3) + ' weitere' : und(l); }, tut = r => was(r) + (r.tat == 'b' ? ' blockieren' : ' erlauben');
const TAGE = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'], TAGK = TAGE.map(t => t.slice(0, 2));
const tagText = r => { const t = [...r.tage || []].sort((a, b) => a - b), n = t.length; return !n || n == 7 ? '' : n > 2 && t[n - 1] - t[0] == n - 1 ? TAGK[t[0]] + ' bis ' + TAGK[t[n - 1]] : und(t.map(x => TAGK[x])); };
const zeitweise = r => !!(r.von || tagText(r)), wann = r => [tagText(r), r.von && r.von + ' bis ' + r.bis + ' Uhr'].filter(Boolean).join(', ') || 'Immer', wannK = r => zeitweise(r) ? wann(r) : 'immer';
const stufe = (wer, d) => wer.includes('d:' + d.id) ? 3 : d.g && wer.includes('g:' + d.g) ? 2 : d.netz && wer.includes('n:' + d.netz) ? 1 : wer.includes('alle') ? 0 : -1;
const satz = r => was(r) && r.wer.length ? `${esc(was(r))} ${r.art == 'kat' && wasL(r).length > 1 ? 'werden' : 'wird'} ${r.tat == 'b' ? 'blockiert' : 'erlaubt'} für ${werText(r)}, ${r.von ? (tagText(r) || 'täglich') + ' von ' + r.von + ' bis ' + r.bis + ' Uhr' : tagText(r) ? tagText(r) + ' ganztägig' : 'immer'}.${r.von > r.bis && tagText(r) ? ' Nach Mitternacht zählt der Tag, an dem es begonnen hat.' : ''}` : 'Wähle aus, was die Regel betrifft und für wen sie gilt.';
const zu = '<button class="ib zu" data-zu aria-label="Schließen">' + I('x') + '</button>';
const umW = (l, w) => w == 'alle' ? ['alle'] : l.includes(w) ? l.filter(x => x != w) : [...l.filter(x => x != 'alle'), w];
const werWahl = (wer, a) => {
  const g = Object.keys(GF).filter(x => admin() || S0.gruppen.some(y => y.id == x)), n = admin() ? Object.entries(NETZ) : [], b = (w, t) => `<button data-${a}="${esc(w)}" aria-pressed="${wer.includes(w)}">${t}</button>`;
  return (admin() ? `<div class="ch">${b('alle', 'Alle Geräte')}</div>` : '') + (g.length ? `<h4>Gruppen</h4><div class="ch">${g.map(x => b('g:' + x, esc(G[x]))).join('')}</div>` : '')
    + `<h4>Einzelne Geräte</h4><div class="ch">${D.filter(d => !d.neu && d.ips.length && d.id != '127.0.0.1' && d.id != '::1').map(d => b('d:' + d.id, FI(d.sy, gfarbe(d)) + esc(d.name))).join('') || '<span class="m">Noch keine benannten Geräte.</span>'}</div>`
    + (n.length ? `<h4>Netze</h4><div class="ch">${n.map(([k, x]) => b('n:' + k, esc(x[0]))).join('')}</div>` : '');
};
const regelKlein = (l, leer) => l.length ? l.map(r => `<button class="rz" data-re="${esc(r.id)}" style="grid-template-columns:minmax(0,1fr)"><span class="nm">${I(r.tat == 'b' ? 'stop' : 'ok')}<span>${esc(tut(r))}<small>${werText(r)}, ${r.an ? wannK(r) : 'ausgeschaltet'}</small></span></span></button>`).join('') : `<p class="m">${leer}</p>`;
function neueRegel(x) { entw = { id: '', tat: 'b', art: 'kat', kat: [], dienst: [], dom: '', wer: [], von: '', bis: '', tage: [], an: true, aend: true, ...x }; fehler = ''; geh('regeln', 'neu'); }

const editor = () => {
  const e = entw;
  if (!e.aend) return `<div class="kd">${FT(e.tat == 'b' ? 'stop' : 'ok', e.tat == 'b' ? 'var(--bad)' : 'var(--ok)')}<div><h2>${esc(tut(e))}</h2></div>${zu}</div><div class="satz2">${satz(e)}</div><p class="m">${darfRegeln() ? 'Diese Regel gilt nicht nur für deine Gruppen. Ändern kann sie ein Admin.' : 'Regeln ändern können Admins und Eltern.'}</p>`;
  const kat = [...new Set([...(S0.kategorien || []), ...e.kat])], kb = k => `<button data-ek="${esc(k)}" aria-pressed="${e.kat.includes(k)}">${FI(KATS[k] || 'globe', kf(k))}${esc(k)}</button>`;
  return `<div class="kd"><div><h2>${e.id ? 'Regel ändern' : 'Neue Regel'}</h2></div>${zu}</div>
<div class="ab"><div class="ch">${[['b', 'Blockieren', 'stop'], ['e', 'Erlauben', 'ok']].map(x => `<button data-et="${x[0]}" aria-pressed="${e.tat == x[0]}">${I(x[2])}${x[1]}</button>`).join('')}</div></div>
<div class="ab"><h3>Was</h3><div class="seg" style="margin:0 0 8px -11px">${[['kat', 'Dienste und Kategorien'], ['dom', 'Eine Domain']].map(x => `<button data-ea="${x[0]}" class="${e.art == x[0] ? 'on' : ''}" aria-pressed="${e.art == x[0]}">${x[1]}</button>`).join('')}</div>
${e.art == 'kat' ? `${dienstWahl(e)}<h4>Ganze Kategorien</h4>${e.kat.length ? `<div class="ch">${e.kat.map(kb).join('')}</div>` : ''}${kat.length ? `<details class="auf1" data-kauf="ekat" ${kOffen.has('ekat') ? 'open' : ''}><summary>${e.kat.length ? 'Weitere Kategorien' : 'Kategorie auswählen'}</summary><div class="ch">${kat.filter(k => !e.kat.includes(k)).map(kb).join('')}</div></details>` : '<span class="m">Die Kategorien werden gerade geladen.</span>'}` : `<input class="feld" id="edom" value="${esc(e.dom)}" placeholder="beispiel.de" aria-label="Domain" autocomplete="off" spellcheck="false"><p class="m s" style="margin-top:6px">Gilt auch für alle Unterdomains.</p>`}</div>
<div class="ab"><h3>Für wen</h3>${werWahl(e.wer, 'ew')}</div>
<div class="ab"><h3>Wann</h3><div class="ch"><button data-ez="0" aria-pressed="${!e.von}">Ganztägig</button><button data-ez="1" aria-pressed="${!!e.von}">Zu bestimmten Zeiten</button></div>${e.von ? `<div class="zt"><input class="feld" type="time" id="evon" value="${e.von}" aria-label="Von"><span>bis</span><input class="feld" type="time" id="ebis" value="${e.bis}" aria-label="Bis"></div>` : ''}<h4 id="etage">An diesen Tagen</h4><div class="ch tage" role="group" aria-labelledby="etage">${TAGE.map((t, i) => `<button data-edt="${i}" aria-label="${t}" aria-pressed="${!e.tage?.length || e.tage.includes(i)}">${TAGK[i]}</button>`).join('')}</div></div>
<div class="fuss"><div class="satz2" id="esatz">${satz(e)}</div>${fehlz()}
<div class="zeile"><button class="btn h" data-save>Regel speichern</button>${e.id ? '<button class="btn rot" style="flex:none" data-del>Löschen</button>' : ''}</div></div>`;
};
const fehlz = () => fehler ? `<p class="fehl" role="alert">${esc(fehler)}</p>` : '';

// Rahmen
const schlecht = t => sag(t, null, true);
function sag(t, zur, fehl) {
  const s = $('#sag'); if (fehl && !s.hidden && s._t == t) return;
  s._t = t; s.replaceChildren(t); s.classList.toggle('schlecht', !!fehl); clearTimeout(tm); s.hidden = false;
  if (fehl) { const b = document.createElement('button'); b.textContent = 'Schließen'; b.onclick = () => s.hidden = true; s.append(b); return; }
  if (zur) { const b = document.createElement('button'); b.textContent = 'Rückgängig'; b.onclick = () => { s.hidden = true; tu(zur); }; s.append(b); } else s.append(document.createElement('span'));
  tm = setTimeout(() => s.hidden = true, 6000);
}
const pauseBis = () => laeuft(S0.pause_bis);
let navH = '', hauptH = '', seiteH = '';
function nav(leise) {
  const p = pauseBis(), n = [['start', 'home', 'Übersicht', '']], an = mitglied() || gast() ? 0 : stehtListe().length;
  if (!gast()) n.push(['log', 'list', 'Protokoll', ''], ['geraete', 'laptop', 'Geräte', D.length], ['kinder', 'clock', darfRegeln() ? 'Kinderschutz' : 'Meine Zeit', '']);
  if (admin()) n.push(['meld', 'bell', 'Meldungen', ''], ['gruppen', 'leute', 'Gruppen', S0.gruppen.length]);
  if (darfRegeln()) n.push(['dienste', 'tv', 'Dienste', '']);
  if (!gast()) n.push(['regeln', 'regel', 'Regeln', regeln.filter(r => r.an).length]);
  if (admin()) n.push(['listen', 'shield', 'Listen', S0.listen.filter(l => l.an).length]);
  if (admin() && S0.ki && S0.ki_einstellung.fragen) n.push(['ki', 'spark', 'KI fragen', '']);
  if (admin()) n.push(['', '', 'Einrichtung'], ['aufl', 'globe', 'Auflösung', ''], ['netz', 'netz', 'Netzwerk', S0.netze.length || ''], ['benutzer', 'schloss', 'Benutzer', S0.benutzer.length], ['server', 'server', 'Server', 1 + S0.verbund.neben.filter(x => zeitp(x.zuletzt)).length], ['einst', 'zahn', 'Einstellungen', '']);
  const mz = meldZahl();
  // Am Handy bleiben vier Punkte fest, der Rest steckt hinter „Mehr“.
  const fest = n.length < 6 ? n.length : 4, rest = n.slice(fest), knopf = x => !x[0] ? `<h2 class="nt">${x[2]}</h2>` : `<button class="ni ${seite == x[0] ? 'on' : ''}" data-s="${x[0]}" ${seite == x[0] ? 'aria-current="page"' : ''}>${I(x[1])}<span>${x[2]}</span>${x[0] == 'start' && an ? `<em class="zhl" title="Steht an">${an}<span class="vh"> stehen an</span></em>` : x[0] == 'meld' && mz ? `<em class="zhl" title="Neu oder offen">${mz}<span class="vh"> neu oder offen</span></em>` : `<em>${x[3]}</em>`}</button>`;
  const neuN = `<div class="schild ${p ? 'aus' : ''}"><b>${p ? 'Schutz ist aus' : 'Schutz ist an'}</b><span>${p ? gross(pauseText(p)) : z(S0.blockiert_heute) + ' heute blockiert'}</span>${admin() ? p ? '<button data-pause>Jetzt einschalten</button>' : pauseWahl() : ''}</div>`
    + n.slice(0, fest).map(knopf).join('')
    + (rest.length ? `<div class="nrest" id="nrest">${rest.map(knopf).join('')}</div><button class="ni nmehr ${rest.some(x => x[0] == seite) ? 'on' : ''}" data-m="nmehr" aria-expanded="${navAuf}" aria-controls="nrest">${I(navAuf ? 'x' : 'mehr')}<span>Mehr</span>${mz && !navAuf ? `<em class="zhl">${mz}<span class="vh"> neue Meldungen</span></em>` : ''}</button>` : '')
    + betriebFeld();
  if (leise && neuN == navH) return; navH = neuN; $('#nav').innerHTML = neuN;
  $('#nav').classList.toggle('offen', navAuf);
  $('#konto').innerHTML = `<span class="ini">${esc([...S0.ich.name][0]?.toUpperCase() || '?')}</span>`;
  $('.suche').style.visibility = gast() ? 'hidden' : '';
  $('#such').placeholder = { dienste: 'Dienst suchen', listen: 'Liste suchen' }[seite] || 'Gerät oder Domain suchen';
}
const handy = () => { const p = pauseBis(); return `<div class="handy"><b>${p ? 'Schutz ist aus ' + pauseText(p) : 'Schutz ist an'}</b>${admin() ? p ? '<button class="btn" data-pause>Einschalten</button>' : pauseWahl() : ''}</div>`; };
const gruppenwahl = () => { const g = Object.entries(G); return g.length < 3 ? '' : g.map(([k, t]) => `<button data-g="${esc(k)}" class="${grp == k ? 'on' : ''}" aria-pressed="${grp == k}">${esc(t)}</button>`).join(''); };

// Übersicht
const katFeld = r => {
  const l = r.kat.map(([k, n]) => {
    const x = {}; r.dm.forEach(d => { if (KAT[d.q] == k && d.n > d.b) x[DN[d.q] || d.q] = (x[DN[d.q] || d.q] || 0) + d.n - d.b; });
    return [k, n, Object.entries(x).sort((a, b) => b[1] - a[1]).slice(0, 3).map(q => q[0])];
  }), e = r.n - r.b;
  return `<section class="kgk"><div class="fh"><h2>Kategorien</h2><span class="m s">Anteil an den erlaubten Anfragen</span>${darfRegeln() ? '<button class="lk" data-nr>Regel erstellen</button>' : ''}</div>${((liste, f) => f == 'balken' || !l.length ? liste : formMit(f, l.slice(0, 8).map(k => [k[0], k[1], kf(k[0])]), e, liste))(`<div class="kgr ${formVon('womit') == 'balken' ? '' : 'ohne'}">${l.map(k => `<button class="rz ${wahl == 'k:' + k[0] ? 'on' : ''}" data-ka="${esc(k[0])}" style="--f:${kf(k[0])}"><span class="nm">${FT(KATS[k[0]] || 'globe', kf(k[0]))}<span>${esc(k[0])}<small class="cut">${esc(k[2].join(', '))}</small></span></span><b class="num">${z(k[1])}</b><span class="r num">${pz(k[1], e)}</span><span class="bar"><i style="width:${k[1] / l[0][1] * 100}%"></i></span></button>`).join('') || '<p class="m">Noch keine Anfrage an einen bekannten Dienst.</p>'}</div>`, formVon('womit'))}${apOhne(r, e)}</section>`;
};
const ablauf = () => {
  const v = D.filter(d => d.n && (grp == 'alle' || d.g == grp)), st = new Date().getHours();
  return `<section class="abl"><div class="fh"><h2>Tagesablauf</h2><span class="m s">Wann welches Gerät heute aktiv war, kräftiger heißt mehr Anfragen</span></div>${v.map(d => {
    const h = d.hn.map((x, i) => x + d.hb[i]), m = Math.max(...h);
    return `<button class="az ${wahl == d.id ? 'on' : ''}" data-d="${esc(d.id)}" aria-label="${esc(d.name)}, am aktivsten um ${h.indexOf(m)} Uhr"><span class="nm">${FI(d.sy, gfarbe(d))}<span class="cut">${esc(d.name)}</span></span><span class="ze" style="--f:${gfarbe(d)}">${h.map((x, i) => i > st ? '<i class="zk"></i>' : `<i style="--a:${x ? (.14 + .86 * (x / m) ** 1.3).toFixed(2) : 0}"></i>`).join('')}</span></button>`;
  }).join('') || '<p class="m">Heute war noch kein Gerät aktiv.</p>'}${v.length ? `<div class="az"><span></span><span class="ze">${[0, 6, 12, 18].map(x => `<span>${x} Uhr</span>`).join('')}</span></div>` : ''}${grp == 'alle' && v.length ? `<div class="leg" style="margin-left:0">${Object.keys(GF).filter(g => v.some(d => d.g == g)).map(g => `<span><i class="q" style="--f:${GF[g]}"></i>${esc(G[g])}</span>`).join('')}</div>` : ''}</section>`;
};

// Für Mitglieder nur, was sie selbst betrifft, ohne Technikwerte
const schlicht = () => {
  const n = D.reduce((a, d) => a + d.n, 0), b = D.reduce((a, d) => a + d.b, 0), x = {}; D.forEach(d => d.q.forEach(([q, , y]) => { if (y) x[q] = (x[q] || 0) + y; }));
  const l = Object.entries(x).sort((u, v) => v[1] - u[1]).slice(0, 6);
  return `<div class="titel"><h1>Übersicht</h1></div>${handy()}<div class="st2"><div><div class="g num">${z(b)}</div><span class="m">heute für dich blockiert</span></div><div><div class="g num">${z(n - b)}</div><span class="m">heute erlaubt</span></div></div><div class="nurklein" style="padding-top:18px">${steht()}</div>
<div class="ein"><h2>${D.length == 1 ? 'Dein Gerät' : 'Deine Geräte'}</h2>${D.map(d => `<div class="mgz"><button class="rz ${wahl == d.id ? 'on' : ''}" data-d="${esc(d.id)}" style="grid-template-columns:minmax(0,1fr)"><span class="nm">${FT(d.sy, gfarbe(d))}<span><b>${esc(d.name)}</b><small>${d.gesperrt ? 'Internet gesperrt' : d.pause ? 'Schutz ist aus bis ' + uhr(d.pause) + ' Uhr' : 'Geschützt'}</small></span></span></button>${kinderZeit(d)}</div>`).join('') || '<p class="m">Dir ist noch kein Gerät zugewiesen. Das kann ein Admin unter „Benutzer“ ändern.</p>'}</div>
${l.length ? `<div class="ein" style="padding-top:0"><h2>Heute blockiert</h2><p class="m" style="margin-bottom:6px">Fehlt dir etwas? Tippe es an und bitte um Freigabe.</p>${l.map(([q, c]) => `<button class="rz ${wahl == 'q:' + q ? 'on' : ''}" data-q="${esc(q)}" style="grid-template-columns:minmax(0,1fr) auto"><span class="nm">${FI('stop', 'var(--data)')}<span class="cut">${esc(q)}</span></span><span class="m s num">${c}-mal</span></button>`).join('')}</div>` : ''}`;
};

// Reihenfolge der Geräte
const GORD = [['neu', 'Neue zuerst'], ['viel', 'Meiste Anfragen zuerst'], ['blockiert', 'Meist blockierte zuerst'], ['name', 'Nach Name']];
let gOrd = merk.lies('gord', 'neu');
document.addEventListener('change', e => { if (e.target.id == 'gord') { gOrd = e.target.value; merk.setze('gord', gOrd); alles(); } });

const S = {
  start() {
    if (mitglied()) return schlicht();
    if (gast()) return `<div class="titel"><h1>Übersicht</h1></div>${handy()}<div class="st2"><div><div class="g num">${z(S0.anfragen_heute)}</div><span class="m">Anfragen seit 0 Uhr</span></div><div><div class="g num">${z(S0.blockiert_heute)}</div><span class="m">davon blockiert</span></div><div><div class="g num">${pz(S0.blockiert_heute, S0.anfragen_heute)}</div><span class="m">Anteil</span></div></div><div class="ein">${hilfe()}</div>`;
    const r = rechne(), max = a => Math.max(1, ...a.map(x => x[1]));
    // Zeile: [Name (fertiges HTML), Zahl, Symbol, Attribut, Auswahl, Stapel, Farbe]
    const zeilen = (l, c, sum, fb) => l.map((x, i) => `<${x[3] ? 'button ' + x[3] : 'div'} class="rz ${wahl && wahl === x[4] ? 'on' : ''}" style="--f:${c}"><span class="nm">${fb ? `<i class="q" style="--f:${fb[i]}"></i>` : ''}${x[2] ? x[6] ? FI(x[2], x[6]) : I(x[2]) : ''}<span class="cut">${x[0]}</span></span><b class="num">${z(x[1])}</b><span class="r num">${pz(x[1], sum)}</span>${fb ? '' : `<span class="bar"><i class="${x[5] ? 'st' : ''}" style="width:${x[1] / max(l) * 100}%${x[6] && !x[5] ? ';background:' + x[6] : ''}">${x[5] || ''}</i></span>`}</${x[3] ? 'button' : 'div'}>`).join('') || '<p class="m">Nichts in diesem Zeitraum.</p>';
    const reihe = (l, c, sum) => { const f = formVon(feld); if (f == 'balken' || !l.length) return zeilen(l, c, sum); const fb = formFarben(l.map(x => [x[0], x[1], feld == 'blockiert' ? '' : x[6]])); return formMit(f, l.map((x, i) => [x[0].replace(/<[^>]*>/g, '').trim(), x[1], fb[i]]), sum, zeilen(l, c, sum, fb)); };
    let feld = '';
    const ktop = r.kat.slice(0, 6).map(x => x[0]), bunt = sicht == 'gruppen' || sicht == 'kat', gs = [...Object.keys(GF).filter(g => r.k.some(x => x.g[g])), ''].filter(g => g || r.k.some(x => x.g['']));
    const seg = sicht == 'gruppen' ? gs.map(g => [g, g ? G[g] : 'Ohne Gruppe', GF[g] || 'var(--grau)']) : sicht == 'kat' ? [...ktop.map(k => [k, k, kf(k)]), ['', 'Andere', 'var(--grau)']] : ART;
    const wert = (x, a) => sicht == 'gruppen' ? x.g[a] || 0 : sicht == 'kat' ? a ? x.kat[a] || 0 : x.n - x.b - ktop.reduce((s, k) => s + (x.kat[k] || 0), 0) : x[a], ms = x => x.n ? x.ms / x.n : 0;
    const hoch = Math.max(1, ...r.k.map(x => sicht == 'zeit' ? ms(x) : seg.reduce((s, a) => s + wert(x, a[0]), 0))), rohw = hoch / 4, p10 = 10 ** Math.floor(Math.log10(rohw));
    const st = sicht != 'zeit' && hoch <= 4 ? 1 : [1, 1.5, 2, 2.5, 3, 4, 5, 7.5, 10].map(f => f * p10).find(f => f >= rohw && (sicht == 'zeit' || Number.isInteger(f))) || Math.ceil(rohw), ob = st * 4, off = r.k.filter(x => !x.zu), nk = r.k.length;
    const lang = S0.listen.filter(l => l.an).reduce((a, l) => a + l.domains, 0), schnitt = r.n ? r.ms / r.n : 0;
    const domz = (x, n, i) => [esc(x.q) + (i && frei(x.q) ? ' <span class="m s">freigegeben</span>' : ''), n, i ? 'stop' : KATS[KAT[x.q]] || 'globe', `data-q="${esc(x.q)}"`, 'q:' + x.q, '', i ? 'var(--data)' : kf(KAT[x.q])];
    const F = {
      geraete: () => reihe(r.ge.slice(0, 6).map(x => [esc(x.d.name), x.n, x.d.sy, x.d.weg ? '' : `data-d="${esc(x.d.id)}"`, x.d.id, stapel(mix(x.kat, x.b, x.n)), gfarbe(x.d)]), 'var(--c1)', r.n),
      blockiert: () => reihe(r.dm.filter(x => x.b).sort((a, b) => b.b - a.b).slice(0, 6).map(x => domz(x, x.b, true)), 'var(--data)', r.b),
      gefragt: () => reihe(r.dm.filter(x => x.n > x.b).sort((a, b) => b.n - b.b - a.n + a.b).slice(0, 6).map(x => domz(x, x.n - x.b)), 'var(--c1)', r.n - r.b),
      grund: () => reihe(r.gr.slice(0, 6).map(x => { const l = S0.listen.find(y => y.name == x[0]), s = l ? lf(l.id) : /^(Betrugs|Heimnetz-S)/.test(x[0]) ? ['shield', 'var(--bad)'] : x[0] == 'Eigene Regeln' ? ['regel', kf('KI')] : ['stop', 'var(--grau)']; return [esc(x[0]), x[1], s[0], '', '', '', s[1]]; }), 'var(--data)', r.b),
      typen: () => { const t = { A: 'A, Adresse über IPv4', AAAA: 'AAAA, Adresse über IPv6', HTTPS: 'HTTPS, Verbindungsdaten', PTR: 'PTR, Name zu einer Adresse', MX: 'MX, Mailserver', TXT: 'TXT, Texteinträge', SRV: 'SRV, Dienste' }; return reihe(r.typ.slice(0, 6).map(x => [esc(t[x[0]] || x[0] || 'Unbekannt'), x[1]]), 'var(--c1)', r.n); },
      gruppen: () => reihe(gs.map(g => [g ? esc(G[g]) : 'Ohne Gruppe', r.k.reduce((a, x) => a + (x.g[g] || 0), 0), 'leute', '', '', '', GF[g] || 'var(--grau)']).filter(x => x[1]).sort((a, b) => b[1] - a[1]), 'var(--c1)', r.n)
    };
    const mehr = { geraete: '<button class="lk" data-s="geraete">Alle Geräte</button>', blockiert: '<button class="lk" data-zf="b">Im Protokoll</button>', gefragt: '<button class="lk" data-zf="e">Im Protokoll</button>', grund: admin() ? '<button class="lk" data-s="listen">Listen</button>' : '' };
    return `<div class="titel"><h1>Übersicht</h1><div class="seg">${[[1, 'Heute'], [7, '7 Tage'], [30, '30 Tage']].map(x => `<button data-z="${x[0]}" class="${zeit == x[0] ? 'on' : ''}" aria-pressed="${zeit == x[0]}">${x[1]}</button>`).join('')}</div><div class="seg" style="margin-left:auto">${gruppenwahl()}</div><button class="btn anpk" data-an aria-expanded="${anp}" aria-label="Übersicht anpassen">${I('zahn')}<span>Anpassen</span></button></div>${anp ? formTafel() : ''}${handy()}
<div class="start"><div class="held"><div class="kz"><div><div class="g num">${z(r.n)}</div><span class="m">Anfragen ${zeit == 1 ? 'seit 0 Uhr' : 'in ' + zeit + ' Tagen'}</span></div><dl><div><dd class="num">${z(r.ge.length)}</dd><dt>${r.ge.length == 1 ? 'Gerät' : 'Geräte'}</dt></div><div><dd class="num">${z(r.verschieden)}</dd><dt>${r.verschieden == 1 ? 'Domain' : 'Domains'}</dt></div><div><dd class="num">${schnitt.toLocaleString(LOC, { maximumFractionDigits: schnitt < 10 ? 1 : 0 })} ms</dd><dt>Antwortzeit</dt></div><div><dd class="num">${lang >= 1e6 ? (lang / 1e6).toLocaleString(LOC, { maximumFractionDigits: 2 }) + ' Mio.' : z(lang)}</dd><dt>Domains auf Listen</dt></div></dl></div>
${r.n ? formAntwort(r) : `<p class="leg0">${zeit == 1 && grp == 'alle' && admin() ? 'Noch keine Anfrage. Trage diesen Server in deinem Router als DNS-Server ein, dann erscheinen hier alle Geräte.</p><p><button class="btn h" data-m="rtauf">Router einrichten</button>' : 'In dieser Auswahl gibt es keine Anfragen.'}</p>`}
</div><div class="nurklein">${steht()}</div>${admin() && felder.has('dns') ? dtKachel() : ''}
<div class="dia"><div class="dk"><div class="seg">${[['antwort', 'Antworten'], ['kat', 'Kategorien'], ['gruppen', 'Gruppen'], ['zeit', 'Antwortzeit']].map(x => `<button data-si="${x[0]}" class="${sicht == x[0] ? 'on' : ''}" aria-pressed="${sicht == x[0]}">${x[1]}</button>`).join('')}</div><span id="lese" class="num"></span></div>
<div class="fl">${[0, 1, 2, 3, 4].map(i => `<div class="li" style="bottom:${i * 25}%"><span class="num">${z(+(st * i).toFixed(2))}${sicht == 'zeit' && i == 4 ? ' ms' : ''}</span></div>`).join('')}
${sicht == 'zeit' ? `<svg class="lin" viewBox="0 0 ${nk} 100" preserveAspectRatio="none"><path d="M${off.map((x, i) => i + .5 + ' ' + (100 - ms(x) / ob * 100)).join('L')}" fill="none" stroke="var(--c1)" stroke-width="2.5" stroke-linejoin="round" vector-effect="non-scaling-stroke"/></svg>` : ''}
<div class="sa">${r.k.map(x => `<button ${x.zu ? 'disabled' : ''} data-t="${esc(x.l + ': ' + (sicht == 'zeit' ? Math.round(ms(x)) + ' ms im Schnitt' : seg.map(a => z(wert(x, a[0])) + ' ' + (bunt ? a[1] : { b: 'blockiert', c: 'Zwischenspeicher', s: 'selbst aufgelöst', o: 'über Anbieter' }[a[0]])).join(', ')))}" aria-label="${esc(x.l)}">${sicht == 'zeit' ? '' : seg.slice().reverse().map(a => [a, wert(x, a[0])]).filter(a => a[1] > 0).map(([a, w]) => `<i class="${sicht == 'antwort' && hellK && hellK != a[0] ? 'matt' : ''}" style="--f:${a[2]};height:${w / ob * 100}%"></i>`).join('')}</button>`).join('')}</div></div>
<div class="xa">${r.k.map((x, i) => i % (zeit == 7 ? 1 : 6) == 0 ? `<span style="flex:${zeit == 7 ? 1 : Math.min(6, nk - i)}">${x.l}</span>` : '').join('')}</div>
${bunt ? `<div class="leg">${seg.map(a => `<span><i class="q" style="--f:${a[2]}"></i>${esc(a[1])}</span>`).join('')}</div>` : ''}</div>
${felder.has('womit') ? katFeld(r) : ''}${felder.has('ablauf') ? ablauf() : ''}<div class="fe">${Object.keys(F).filter(f => felder.has(f)).map(f => `<section class="f-${f}"><div class="fh"><h2>${FELD[f]}</h2>${mehr[f] || ''}</div>${(feld = f, F[f]())}</section>`).join('')}</div></div>`;
  },

  geraete() {
    const v = D.filter(d => (grp == 'alle' || d.g == grp) && (d.name + ' ' + d.ips.join(' ')).toLowerCase().includes(such.toLowerCase())).sort((a, b) => gOrd == 'name' ? a.name.localeCompare(b.name, SPRACHE, { numeric: true }) : gOrd == 'viel' ? b.n - a.n : gOrd == 'blockiert' ? b.b / (b.n || 1) - a.b / (a.n || 1) : !!b.neu - !!a.neu);
    return `<div class="titel"><h1>Geräte</h1><div class="seg">${gruppenwahl()}</div><span class="rechts">${D.length > 2 ? `<select class="feld" id="gord" aria-label="Reihenfolge">${optl(GORD, gOrd)}</select>` : ''}${admin() ? '<button class="btn h" data-gneu>Gerät hinzufügen</button>' : ''}</span></div>${gvTeil()}
<div class="tab"><div class="gr gk"><span>Gerät</span><span class="r">Anfragen</span><span>Blockiert</span><span>Verlauf heute</span></div>
${v.map(d => {
      const m = Math.max(1, ...d.hn.map((x, i) => x + d.hb[i]));
      return `<button class="gr gz ${wahl == d.id ? 'on' : ''}" data-d="${esc(d.id)}"><span class="n ${d.neu ? 'neu1' : ''}">${FT(d.sy, gfarbe(d))}<span style="min-width:0"><b class="cut">${esc(d.name)}</b><small>${d.gesperrt ? 'Internet gesperrt' : d.pause ? 'Schutz ist aus bis ' + uhr(d.pause) + ' Uhr' : (d.neu ? 'Neu' + (d.erkannt?.art ? ', vermutlich ' + GNAME[d.erkannt.art] : '') + (d.g ? ', Gruppe ' + esc(G[d.g]) : '') : esc(G[d.g] || 'Ohne Gruppe')) + (d.automatisch ? ', automatisch' : '')}${vorbei(d) ? '<span class="wauf">, geht vermutlich am Blocker vorbei</span>' : ''}</small></span></span><span class="r num">${z(d.n)}</span><span class="ant num"><span>${pz(d.b, d.n)}</span><span class="bar"><i style="width:${d.n ? d.b / d.n * 100 : 0}%"></i></span></span><span class="puls">${d.hn.map((x, i) => `<span><i style="height:${x / m * 26}px"></i><i style="height:${d.hb[i] / m * 26}px"></i></span>`).join('')}</span></button>`;
    }).join('')}</div><p class="leer ${v.length ? '' : 'da'}">${D.length ? 'Kein Gerät passt dazu. Suche nach einem anderen Namen oder wähle „Alle“.' : admin() ? 'Noch kein Gerät. Sobald eines diesen Server als DNS-Server nutzt, erscheint es hier.' : 'Dir ist noch kein Gerät zugewiesen. Das kann ein Admin unter „Benutzer“ ändern.'}</p>${admin() && v.length ? '<p class="m s dhin">Tippe ein Gerät an, um seine Gruppe zu wählen. Mehrere auf einmal ordnest du unter „Gruppen“ zu. <button class="lk" data-s="gruppen">Gruppen öffnen</button></p>' : ''}`;
  },

  regeln() {
    return `<div class="titel"><h1>Regeln</h1>${darfRegeln() ? '<button class="btn h" data-nr>Neue Regel</button>' : ''}</div><div class="tab">${regeln.length ? '<div class="rg gk"><span>Regel</span><span>Gilt für</span><span>Wann</span><span></span></div>' : ''}${[['Blockiert', regeln.filter(r => r.an && r.tat == 'b')], ['Erlaubt', regeln.filter(r => r.an && r.tat != 'b')], ['Ausgeschaltet', regeln.filter(r => !r.an)]].filter(x => x[1].length).map(([t, l]) => `<h2 class="rgt">${t}<em class="num">${l.length}</em></h2>${l.map(r => `<div class="rg ${wahl === r.id ? 'on' : ''} ${r.an ? '' : 'ausg'}"><div class="n">${FT(r.tat == 'b' ? 'stop' : 'ok', r.tat == 'b' ? 'var(--bad)' : 'var(--ok)')}<div><button class="haupt" data-re="${esc(r.id)}"><b>${esc(tut(r))}</b></button><small class="nurhandy">${werText(r)}, ${wannK(r)}</small></div></div><span>${gross(werText(r))}</span><span class="m num s">${wann(r)}</span>${r.aend ? `<button class="sw" role="switch" aria-checked="${r.an}" aria-label="${esc(tut(r))}" data-ran="${esc(r.id)}"></button>` : '<span></span>'}</div>`).join('')}`).join('') || `<p class="leer da">${darfRegeln() ? 'Noch keine Regel. Lege fest, was für einzelne Geräte, Gruppen oder Netze gelten soll.' : 'Für deine Geräte gibt es keine eigenen Regeln.'}</p>`}</div>
${D.length ? `<div class="ein"><h2>Was gilt gerade?</h2><p class="m" style="margin-bottom:12px">Prüfe, ob ein Gerät eine Domain jetzt erreicht.</p><div class="pruefe"><label>Gerät<select class="feld" id="prg">${D.map(d => `<option value="${esc(d.id)}" ${d.id == prG ? 'selected' : ''}>${esc(d.name)}</option>`).join('')}</select></label><label>Domain<input class="feld" id="prd" value="${esc(prD)}" placeholder="beispiel.de" autocomplete="off" spellcheck="false"></label></div><div id="prerg" role="status">${prE}</div></div>` : ''}
<div class="ein" style="padding-top:0">${auf('rwid', 'Wenn sich Regeln widersprechen', `<p class="m">Die genauere Regel gewinnt, in dieser Reihenfolge:</p><ol class="rang"><li>Einzelnes Gerät</li><li>Gruppe</li><li>Netz</li><li>Alle Geräte</li></ol><p class="m" style="margin-top:8px">Auf gleicher Stufe geht eine Domain vor einem Dienst und der vor einer Kategorie, danach Erlauben vor Blockieren.</p>`)}</div>`;
  },

  benutzer: () => `<div class="titel"><h1>Benutzer</h1><button class="btn h" data-bneu>Neuer Benutzer</button></div><div class="tab"><div class="bt gk"><span>Name</span><span>Rolle</span><span>Zugewiesen</span></div>${S0.benutzer.map(b => `<button class="bt bz ${wahl === b.id ? 'on' : ''}" data-b="${esc(b.id)}"><span class="n"><span class="ini">${esc([...b.name][0].toUpperCase())}</span><span style="min-width:0"><b class="cut">${esc(b.name)}</b>${b.id == S0.ich.id || b.einmalcode ? `<small>${[b.id == S0.ich.id && 'Das bist du', b.einmalcode && 'mit Einmalcode'].filter(Boolean).join(', ')}</small>` : ''}</span></span><span>${ROLLEN[b.rolle][0]}</span><span class="m cut">${b.rolle == 'eltern' ? esc(und((b.gruppen || []).map(g => G[g]).filter(Boolean))) || 'Noch keine Gruppe' : b.rolle == 'mitglied' ? esc(und((b.geraete || []).map(g => ger(g)?.name).filter(Boolean))) || 'Noch kein Gerät' : b.rolle == 'admin' ? 'Alles' : 'Nur der Status'}</span></button>`).join('')}</div>
<div class="ein"><h2>Was die Rollen dürfen</h2>${Object.values(ROLLEN).map(r => `<div class="pr"><span>${r[0]}</span><span>${r[1]}</span></div>`).join('')}</div>`,

};

const aufl = f => { const a = structuredClone(S0.aufloesung), alt = S0.aufloesung; f(a); return [() => api('PUT', 'aufloesung', a), () => api('PUT', 'aufloesung', alt)]; };

// Rechte Spalte
const stehtListe = () => {
  const l = [], neu = D.filter(d => d.neu);
  const w = (f, sy, t, x, b) => l.push(`<div class="pkt">${FT(sy, f ? 'var(--warn)' : 'var(--ok)')}<div><b><i class="p ${f ? 'w' : ''}"></i> &nbsp;${t}</b><p>${x}</p>${b || ''}</div></div>`);
  (S0.anfragen || []).forEach(a => mitglied()
    ? w(0, 'clock', a.art == 'zeit' ? 'Mehr Zeit angefragt' : esc(a.domain), a.art == 'zeit' ? wunschText(a) : 'Deine Anfrage wartet auf eine Antwort.')
    : w(1, a.art == 'zeit' ? 'clock' : 'leute', esc(a.name) + (a.art == 'zeit' ? ' bittet um mehr Zeit' : ' bittet um Freigabe'), a.art == 'zeit' ? wunschText(a) : `<b>${esc(a.domain)}</b> für ${esc(gname(a.geraet))}, gefragt ${wann1(new Date(a.zeit))}.`, `<div class="zeile"><button class="btn h" data-ja="${esc(a.id)}">Erlauben</button><button class="btn" data-nein="${esc(a.id)}">Ablehnen</button></div>`));
  if (S0.gestoert) w(1, 'globe', 'Eigenes Auflösen gestört', 'Neue Domains laufen über die Reserve, sofern ein Anbieter eingeschaltet ist.', admin() ? '<button class="lk" data-s="aufl">Ansehen</button>' : '');
  if (admin()) S0.listen.filter(x => x.an && x.fehler).forEach(x => w(1, 'shield', esc(x.name), 'Die Liste ließ sich nicht laden. ' + (zeitp(x.geladen) ? 'Die letzte Fassung gilt weiter.' : 'Prüfe ihre Adresse.'), `<button class="lk" data-lz="${esc(x.id)}">Ansehen</button>`));
  neu.slice(0, 3).forEach(d => w(0, 'phone', 'Neues Gerät', `${esc(d.name)}${d.erkannt?.art ? ', vermutlich ' + GNAME[d.erkannt.art] + ',' : ''} hat heute ${z(d.n)} ${d.n == 1 ? 'Anfrage' : 'Anfragen'} gestellt.`, `<button class="lk" data-d="${esc(d.id)}">Benennen</button>`));
  if (neu.length > 3) w(0, 'laptop', `${neu.length - 3} weitere neue Geräte`, 'Gib ihnen Namen, damit du eigene Regeln anlegen kannst.', '<button class="lk" data-s="geraete">Alle Geräte</button>');
  stehtMehr(w);
  return l;
};
const hilfe = () => `<div class="hilf"><p><b>Ist dieses Gerät geschützt?</b> Finde heraus, ob dein Browser wirklich hier nachfragt.</p><button class="btn" data-m="checkauf">Schutz-Check starten</button></div>`;
const steht = () => `<h2 style="margin-bottom:4px">Steht an</h2>${stehtListe().join('') || '<p class="m" style="padding:10px 0">Alles in Ordnung, nichts zu tun.</p>'}${seite == 'start' && darfRegeln() && D.length ? `<div class="hilf"><p><b>Eine Seite geht nicht?</b> Finde heraus, ob der Blocker schuld ist.</p><button class="btn" data-m="probe" data-w="">Seite geht nicht</button></div>` : ''}${seite == 'start' ? hilfe() : ''}`;
const lz = (l, n) => { const b = l.weg == 'blockiert'; return `<button class="lv ${b ? 'b' : ''} ${n ? 'neu' : ''}" data-q="${esc(l.domain)}">${FI(KATS[l.kat] || 'globe', kf(l.kat))}<span class="cut">${esc(l.domain)}</span><span class="num">${new Date(l.zeit).toLocaleTimeString(LOC)}</span><small class="cut">${esc(gname(l.geraet))}</small>${logUrteil(l)}</button>`; };
// Was der Server selbst fragt, gehört nicht ins Live-Fenster.
const lvz = () => logBuendel(LV.filter(l => !SELBST({ id: l.geraet }))).slice(0, 7).map(n => n[0]);
const liveKopf = () => `<div class="live"><div class="fh"><h2>Live</h2>${tempoWahl()}</div><div id="strom">${lvz().map(l => lz(l)).join('') || '<p class="m">Wartet auf die erste Anfrage.</p>'}</div></div>`;

// Was man mit einer blockierten Domain tun kann, hängt von der Rolle ab.
const freiKnopf = (q, geraete) => {
  const f = frei(q);
  if (admin()) return `<div class="akt">${f ? `<button class="an" data-weg="${esc(f.domain)}">${I('ok')}Freigabe zurücknehmen</button>` : `<button data-fr="10" data-qq="${esc(q)}">${I('clock')}10 Minuten freigeben</button><button data-fr="0" data-qq="${esc(q)}">${I('ok')}Für alle freigeben</button>`}</div><button class="lk" data-nd="${esc(q)}" style="margin:-10px 0 14px">Nur für bestimmte Geräte freigeben</button>`;
  if (rolle() == 'eltern') return `<button class="btn h" data-nd="${esc(q)}" data-fuer="${esc(geraete[0] || '')}" style="width:100%;margin-bottom:20px">Freigabe einrichten</button>`;
  return geraete.filter(ger).map(g => S0.anfragen.some(a => a.geraet == g && a.domain == q) ? `<p class="hold">Für ${esc(gname(g))} ist die Freigabe angefragt.</p>` : `<button class="btn h" data-frag="${esc(q)}" data-geraet="${esc(g)}" style="width:100%;margin-bottom:9px">Freigabe für ${esc(gname(g))} anfragen</button>`).join('') + '<div style="height:12px"></div>';
};
const grundText = g => !g ? '' : g.startsWith('Liste: ') ? 'Steht auf der Liste „' + g.slice(7).replace(/, über die Weiterleitung zu (.*)$/, '“, erreicht über die Weiterleitung zu $1') + (g.includes(', über die Weiterleitung') ? '' : '“') : g.replace(/^Regel: /, 'Eigene Regel: ').replace(/^((?:Betrugs|Heimnetz-S)chutz: )(.)/, (_, a, b) => a + b.toUpperCase());
async function holeGrund(q, g) {
  const k = q + '|' + g; if (grund[k] !== undefined) return; grund[k] = '';
  try { const r = await api('GET', 'pruefen?' + new URLSearchParams({ geraet: g, domain: q })); grund[k] = (r.blockiert ? 'Blockiert. ' : 'Erlaubt. ') + (grundText(r.grund) || 'Keine Regel und keine Liste trifft zu.'); } catch { delete grund[k]; return; }
  if (wahl == 'q:' + q) rand();
}
const domRand = () => {
  const q = wahl.slice(2), r = rechne(), x = r.dm.find(d => d.q == q) || { n: 0, b: 0 }, w = r.ge.map(g => [g.d, g.q.find(y => y[0] == q)?.[1] || 0]).filter(y => y[1]).sort((a, b) => b[1] - a[1]), bl = x.b > 0;
  const wer = w.map(y => y[0].id), g1 = wer.find(ger); if (g1) holeGrund(q, g1);
  return `<div class="kd"><div><h2>${esc(q)}</h2><span class="m num">${bl ? z(x.b) + ' von ' + zahlw(x.n, 'Anfrage', 'Anfragen') + ' blockiert' : zahlw(x.n, 'Anfrage', 'Anfragen')}, ${zeit == 1 ? 'heute' : zeit + ' Tage'}</span></div>${zu}</div>${bl ? freiKnopf(q, wer) : ''}
${g1 ? `<div class="ab"><h3>Gerade für ${esc(gname(g1))}</h3><p class="m">${esc(grund[q + '|' + g1] || 'Wird geprüft …')}</p></div>` : ''}<div class="ab"><h3>Wer fragt danach</h3>${w.map(y => `<div class="top"><span class="cut">${esc(y[0].name)}</span><span class="m num s">${z(y[1])}</span><span class="bar"><i style="width:${y[1] / w[0][1] * 100}%;${bl ? '' : 'background:' + kf(KAT[q])}"></i></span></div>`).join('') || '<p class="m">In dieser Auswahl niemand.</p>'}</div>${KAT[q] ? `<div class="ab"><div class="pr"><span>Kategorie</span><span>${esc(KAT[q])}</span></div>${DN[q] ? `<div class="pr"><span>Dienst</span><span>${esc(DN[q])}</span></div>` : ''}</div>` : ''}${kiKnopf(q, g1)}<button class="btn" data-zeig="${esc(q)}" style="width:100%">Anfragen im Protokoll zeigen</button>`;
};
const logRand = () => {
  const l = L.find(x => x.nr == wahl), b = l.weg == 'blockiert', d = ger(l.geraet), w = WEG[l.weg] || ['', ''], wer = [...new Set(L.filter(x => x.domain == l.domain).map(x => gname(x.geraet)))];
  return `<div class="kd"><div><h2>${esc(l.domain)}</h2><span class="m">${b ? 'Blockiert' : 'Beantwortet'} um ${new Date(l.zeit).toLocaleTimeString(LOC)} Uhr</span></div>${zu}</div>${SELBST({ id: l.geraet }) ? '<p class="hold">Das hat der Server selbst gefragt, zum Beispiel um Blocklisten zu laden oder die KI zu erreichen. Auch dafür gelten deine Listen und Regeln.</p>' : ''}${logTun(l) || (b ? freiKnopf(l.domain, [l.geraet]) : '')}<div class="ab"><h3>Weg der Anfrage</h3><div class="weg"><div>${esc(gname(l.geraet))}<small>${d?.g ? 'Gruppe ' + esc(G[d.g]) : 'Ohne Gruppe'}${l.unterwegs ? ', von unterwegs gefragt' : ''}</small></div><div>${esc(grundText(l.grund) || 'Auf keiner Liste')}<small>${l.kat ? 'Kategorie ' + esc(l.kat) : 'Keine Regel trifft zu'}</small></div><div>${w[0]}<small>${l.ergebnis == 'NXDOMAIN' ? 'Diese Domain gibt es nicht' : l.ergebnis == 'NOERROR' ? w[1] || 'Antwort an das Gerät geschickt' : 'Es kam keine gültige Antwort'}</small></div></div></div>${mitglied() ? '' : `<div class="ab">${[['Typ', logTypen(l.nr) || l.typ], ['Dauer', l.ms.toLocaleString(LOC, { maximumFractionDigits: 1 }) + ' ms'], ...(l.dienst ? [['Dienst', l.dienst]] : [])].map(p => `<div class="pr"><span>${p[0]}</span><span class="num">${esc(p[1])}</span></div>`).join('')}</div>`}<div class="ab"><h3>Im Protokoll gefragt von</h3><p class="m">${esc(wer.join(', '))}</p></div>${logNur(l)}${kiKnopf(l.domain, l.geraet)}${nfTeil(l)}`;
};
const geraetRand = () => {
  const d = ger(wahl); if (!d) return seitenHilfe();
  const m = mix(d.kat, d.b, d.n), eigen = !d.neu && d.id != '127.0.0.1' && d.id != '::1', max = d.q[0]?.[1] || 1, gem = regeln.filter(r => stufe(r.wer, d) >= 0);
  return `<div class="kd">${FT(d.sy, gfarbe(d))}<div><h2>${esc(d.name)}</h2><span class="m">${d.g ? 'Gruppe ' + esc(G[d.g]) : 'Ohne Gruppe'}</span></div>${zu}</div>
${admin() && d.id != '127.0.0.1' && d.id != '::1' ? gruppeWahl(d) : ''}${eigen && darfRegeln() ? `<div class="akt"><button data-gp="${esc(d.id)}" class="${d.pause ? 'an' : ''}">${I('shield')}${d.pause ? 'Schutz einschalten' : 'Schutz 1 Stunde aus'}</button><button data-gs="${esc(d.id)}" class="${d.gesperrt ? 'an' : ''}">${I('stop')}${d.gesperrt ? 'Internet erlauben' : 'Internet sperren'}</button></div>` : ''}${darfRegeln() ? `<button class="btn" data-m="probe" data-w="${esc(d.id)}" style="width:100%;margin-bottom:20px">Seite geht nicht</button>` : ''}${kinderZeit(d)}
${d.n ? `<div class="ab"><h3>Womit heute beschäftigt</h3><div class="mix">${stapel(m)}</div><div class="mixl">${m.map(x => `<span style="--f:${x[2]}"><i class="q"></i><span class="cut">${esc(x[0])}</span><em class="num">${pz(x[1], d.n)}</em></span>`).join('')}</div></div><div class="ab"><h3>Fragt heute am häufigsten nach</h3>${d.q.slice(0, 6).map(([q, n, b]) => `<div class="top"><span class="cut">${esc(q)}</span><span class="m num s">${z(n)}</span><span class="bar"><i style="width:${n / max * 100}%;${b * 2 > n ? '' : 'background:' + kf(KAT[q])}"></i></span></div>`).join('')}</div>` : '<p class="m" style="margin-bottom:20px">Heute noch keine Anfragen.</p>'}
${mitglied() ? '' : `<div class="ab"><div class="pr"><span>Adresse</span><span class="num" style="overflow-wrap:anywhere">${esc(d.ips.join(', '))}</span></div>${d.netz ? `<div class="pr"><span>Netz</span><span>${esc(NETZ[d.netz]?.[0])}</span></div>` : ''}<div class="pr" style="align-items:start;padding-top:5px"><span>Listen</span><span>${S0.listen.filter(l => l.an && stufe(l.fuer, d) >= 0).map(l => esc(l.name)).join(', ') || 'Keine'}</span></div></div>`}
<div class="ab"><h3>Regeln für dieses Gerät</h3>${regelKlein(gem, 'Noch keine eigene Regel.')}${eigen && darfRegeln() ? `<button class="lk" data-nr="d:${esc(d.id)}">Regel hinzufügen</button>` : ''}</div>${ckGeraet(d)}${mitglied() ? '' : erkanntText(d)}<div class="zeile"><button class="btn" data-m="lnur" data-w="geraet|${esc(d.id)}">Im Protokoll zeigen</button>${admin() ? '<button class="btn" data-gbearb>Bearbeiten</button>' : ''}</div>`;
};
const geraetForm = d => `<div class="kd"><div><h2>${d.neu || !d.id ? 'Neues Gerät' : 'Gerät bearbeiten'}</h2>${d.neu ? `<span class="m">Bisher als ${esc(d.id)} bekannt</span>` : ''}</div>${zu}</div>
<label class="lab">Name<input class="feld" id="fname" value="${d.neu && d.name == d.id ? '' : esc(d.name || '')}" placeholder="Zum Beispiel Handy Mia" maxlength="60" autocomplete="off"></label>
<div class="ab"><h3>Art</h3><div class="ch">${GERAETE.map(s => `<button data-eins="sy" data-wert="${s}" aria-pressed="${s == (d.sy || 'laptop')}">${I(s)}${GNAME[s]}</button>`).join('')}</div></div>
<div class="ab"><h3>Gruppe</h3><div class="ch">${[['', 'Automatisch'], ['-', 'Keine'], ...S0.gruppen.map(g => [g.id, g.name])].map(g => `<button data-eins="gr" data-wert="${esc(g[0])}" aria-pressed="${g[0] == (d.gruppe_fest || '')}">${esc(g[1])}</button>`).join('')}</div></div>
<label class="lab">IP-Adressen, mit Komma getrennt<input class="feld" id="fips" value="${esc((d.ips || []).join(', '))}" placeholder="192.168.1.20" autocomplete="off" spellcheck="false"></label>
<p class="m s" style="margin:-6px 0 16px">Am besten gibst du dem Gerät im Router eine feste Adresse.</p><label class="lab">MAC-Adresse, freiwillig<input class="feld" id="fmac" value="${esc(d.mac || '')}" placeholder="aa:bb:cc:00:11:22" autocomplete="off" spellcheck="false"></label><p class="m s" style="margin:-6px 0 16px">Damit wird das Gerät auch nach einem Adresswechsel erkannt, solange es im selben Netz hängt.</p>${d.macs?.length ? `<label class="lab">Weitere MAC-Adressen, mit Komma getrennt<input class="feld" id="fmacs" value="${esc(d.macs.join(', '))}" autocomplete="off" spellcheck="false"></label>` : ''}${fehlz()}
<div class="zeile"><button class="btn h" data-gsave="${esc(d.id || 'neu')}">Speichern</button>${d.id && !d.neu ? `<button class="btn rot" style="flex:none" data-gdel="${esc(d.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>` : ''}</div>`;
const benutzerForm = b => `<div class="kd"><div><h2>${b.id ? 'Benutzer ändern' : 'Neuer Benutzer'}</h2></div>${zu}</div>
<label class="lab">Name<input class="feld" id="bname" value="${esc(b.name || '')}" maxlength="60" autocomplete="off"></label>
<div class="ab"><h3>Rolle</h3><div class="rolle" role="radiogroup" aria-label="Rolle">${Object.entries(ROLLEN).map(([k, r]) => `<button role="radio" data-rolle="${k}" aria-checked="${k == (b.rolle || 'mitglied')}"><span class="ra"></span><span><b>${r[0]}</b><small>${r[1]}</small></span></button>`).join('')}</div></div>
<div class="ab" data-nur="eltern"><h3>Zuständig für</h3><div class="ch">${S0.gruppen.map(g => `<button data-viele="bg" data-wert="${esc(g.id)}" aria-pressed="${(b.gruppen || []).includes(g.id)}">${esc(g.name)}</button>`).join('') || '<span class="m">Lege zuerst unter „Gruppen“ eine Gruppe an.</span>'}</div></div>
<div class="ab" data-nur="mitglied"><h3>Eigene Geräte</h3><div class="ch">${D.filter(d => !d.neu && d.id != '127.0.0.1' && d.id != '::1').map(d => `<button data-viele="bd" data-wert="${esc(d.id)}" aria-pressed="${(b.geraete || []).includes(d.id)}">${FI(d.sy, gfarbe(d))}${esc(d.name)}</button>`).join('') || '<span class="m">Benenne zuerst unter „Geräte“ ein Gerät.</span>'}</div></div>
<label class="lab">${b.id ? 'Neues Passwort, leer lassen zum Behalten' : 'Passwort, mindestens 8 Zeichen'}<input class="feld" id="bpw" type="password" autocomplete="new-password"></label>${b.einmalcode && b.id != S0.ich.id ? `<div class="ab"><h3>Einmalcode</h3><p class="m s" style="margin-bottom:8px">Zum Anmelden braucht dieses Konto einen Code vom Handy. Ist das Handy verloren, setze ihn hier zurück.</p><button class="btn" data-m="ecreset" data-w="${esc(b.id)}" data-sicher="Wirklich zurücksetzen?">Einmalcode zurücksetzen</button></div>` : ''}${fehlz()}
<div class="zeile"><button class="btn h" data-bsave="${esc(b.id || '')}">Speichern</button>${b.id && b.id != S0.ich.id ? `<button class="btn rot" style="flex:none" data-bdel="${esc(b.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>` : ''}</div>`;
const kontoForm = () => `<div class="kd"><span class="ini" style="width:46px;height:46px;font-size:19px">${esc([...S0.ich.name][0].toUpperCase())}</span><div><h2>${esc(S0.ich.name)}</h2><span class="m">${ROLLEN[rolle()][0]}</span></div>${zu}</div><p class="m" style="margin-bottom:22px">${ROLLEN[rolle()][1]}</p>
<form id="pwform"><h3 style="margin-bottom:10px">Passwort ändern</h3><input type="text" autocomplete="username" value="${esc(S0.ich.name)}" hidden><label class="lab">Bisheriges Passwort<input class="feld" id="palt" type="password" autocomplete="current-password"></label><label class="lab">Neues Passwort, mindestens 8 Zeichen<input class="feld" id="pneu" type="password" autocomplete="new-password"></label>${fehlz()}<button class="btn" style="width:100%">Passwort ändern</button></form>${ecTeil()}${sprTeil()}${stilTeil()}
<button class="btn" data-ab style="width:100%;margin-top:28px">Abmelden</button>`;
const listRand = () => {
  const l = S0.listen.find(x => x.id == wahl); if (!l) return seitenHilfe();
  const g = zeitp(l.geladen), eig = !['werbung', 'telemetrie', 'streng', 'schad'].includes(l.id);
  return `<div class="kd">${FT(...lf(l.id))}<div><h2>${esc(l.name)}</h2><span class="m num">${l.an ? z(l.domains) + ' Domains' : 'Ausgeschaltet'}</span></div>${zu}</div><p style="margin-bottom:18px">${esc(l.text)}</p>${l.fehler ? `<p class="hold" style="overflow-wrap:anywhere">${esc(l.fehler)}</p>` : ''}<div class="ab"><h3>Herkunft</h3>${[['Gepflegt von', l.von], ['Ausgabe', l.ausgabe], ['Quelle', l.quelle], ['Lizenz', l.lizenz], ['Geladen', g ? wann1(g) : 'noch nicht']].map(p => `<div class="pr"><span>${p[0]}</span><span style="overflow-wrap:anywhere">${esc(p[1])}</span></div>`).join('')}</div><div class="ab"><h3>Gilt für</h3>${werWahl(l.fuer, 'lk')}</div>${eig ? `<button class="btn rot" data-lweg="${esc(l.id)}" data-sicher="Wirklich entfernen?" style="width:100%">Liste entfernen</button>` : ''}`;
};

function rand(leise) {
  const s = $('#seite'); let h; form = false;
  if (wahl == 'konto') { h = kontoForm(); form = true; }
  else if (wahl == 'check') h = checkRand();
  else if (gast()) h = '<h2>Nur Status</h2><p class="m" style="margin-top:6px">Als Gast siehst du, ob der Schutz läuft. Mehr zeigt dir ein Admin.</p>';
  else if (wahl?.startsWith?.('p:')) h = probeRand();
  else if (seite == 'meld') { h = meldRand(); form = h.includes('data-form'); }
  else if (seite == 'start' && wahl?.startsWith?.('k:')) h = katRand();
  else if (seite == 'start' && wahl?.startsWith?.('q:')) h = domRand();
  else if ((h = kinderRand() ?? mehrRand()) !== undefined) form = h.includes('data-form');
  else if (seite == 'regeln' && wahl && entw) { h = editor(); form = entw.aend; }
  else if (seite == 'listen' && wahl) h = listRand();
  else if (seite == 'benutzer' && wahl) { h = benutzerForm(S0.benutzer.find(b => b.id == wahl) || {}); form = true; }
  else if (seite == 'geraete' && (wahl == 'neu' || wahl?.startsWith?.('f:'))) { h = geraetForm(wahl == 'neu' ? {} : ger(wahl.slice(2)) || {}); form = true; }
  else if ((seite == 'start' || seite == 'geraete') && wahl) h = geraetRand();
  else if (seite == 'log' && wahl !== null) h = logRand();
  else h = seitenHilfe() + (seite == 'start' && !mitglied() ? liveKopf() : '');
  if (leise && h == seiteH) return; seiteH = h;
  s.innerHTML = h;
  nurRolle();
}
const nurRolle = () => { const r = $('[data-rolle][aria-checked=true]')?.dataset.rolle; $$('[data-nur]').forEach(e => e.hidden = e.dataset.nur != r); };

// Fokus und Rollposition überstehen das Neuzeichnen
function fokus() {
  const e = document.activeElement, w = e?.closest('#haupt,#seite,#nav'); if (!w) return null;
  if (e.id) return '#' + CSS.escape(e.id);
  const a = [...e.attributes].filter(x => x.name.startsWith('data-') && !['data-sicher', 'data-fuer', 'data-geraet'].includes(x.name));
  return a.length ? '#' + w.id + ' ' + a.map(x => `[${x.name}="${CSS.escape(x.value)}"]`).join('') : null;
}
// Leise heißt: Nur neu zeichnen, was sich geändert hat.
function alles(leise) {
  if (!S0 || $('#app').hidden) return;
  const f = fokus(), stelle = document.activeElement?.id == 'lsuch' ? document.activeElement.selectionStart : null, h = $('#haupt'), s = $('#seite'), t = h.scrollTop, u = s.scrollTop, n = $('#nav').scrollLeft;
  nav(leise); nebenKopf(); const neu = nebenBanner() + S[seite](); if (!leise || neu != hauptH) { hauptH = neu; h.innerHTML = neu; h.scrollTop = t; } rand(leise); s.scrollTop = u; if (!leise) { merkWeg(); if (seite == 'einst') $('.reiter .on')?.scrollIntoView({ block: 'nearest', inline: 'center' }); } $('#nav').scrollLeft = n;
  if (f && !document.activeElement?.closest('#haupt,#seite,#nav')) { const e = $(f); e?.focus({ preventScroll: true }); if (e?.id == 'lsuch' && stelle !== null) e.setSelectionRange(stelle, stelle); }
}
// Beim Öffnen wandert der Fokus in die rechte Spalte, beim Schließen zurück zur Zeile.
let woher = null, navAuf = false;
const merkWoher = () => { const e = document.activeElement; if (!e?.closest('#seite')) woher = e?.id ? '#' + CSS.escape(e.id) : fokus(); };
function geh(s, w = null) {
  navAuf = false; woher = null;
  if (s != seite) { such = s == 'log' || s == 'geraete' ? such : ''; $('#such').value = such; }
  if (s != seite) { logTag = ''; rZu.clear(); }
  if (s != 'log') logF = logLeer();
  if (s == 'listen' && w) rZeigListe(w);
  seite = s; wahl = w; if (w === null) entw = null; if (w === null || s != 'regeln') fehler = '';
  $('#seite').classList.toggle('auf', w !== null); alles(); $('#haupt').scrollTop = 0; $('#seite').scrollTop = 0;
  $('#nav .on')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  (w === null ? $('#nav').contains(document.activeElement) ? null : $('#haupt') : $('#seite'))?.focus({ preventScroll: true });
  if (s == 'log') ladeLog().then(alles, () => { });
  if (s == 'netz') ladeNetz();
  if (s == 'aufl') ladeSp();
  if (['aufl', 'server', 'start'].includes(s)) dtOeffne();
  if (s == 'listen') ladePf();
  if (s == 'server') haOeffne();
  if (s == 'meld') meldOeffne();
  if (s == 'geraete') ladeSchutz();
}
function waehle(w) { merkWoher(); wahl = w; fehler = ''; $('#seite').classList.add('auf'); alles(); $('#seite').scrollTop = 0; $('#seite').focus({ preventScroll: true }); }
function schliesse() {
  const alt = wahl; wahl = null; entw = null; fehler = ''; $('#seite').classList.remove('auf'); alles();
  if (alt !== null) ((woher && $(woher)) || $('#haupt')).focus({ preventScroll: true }); woher = null;
}
const inForm = async (f, text) => { // Fehler im Formular zeigen, Eingaben behalten
  const b = document.activeElement; if (b?.tagName == 'BUTTON') b.disabled = true;
  try { await f(); await lade(); schliesse(); sag(text); } catch (e) {
    if (!e.message) return;
    fehler = e.message; $('#seite .fehl')?.remove();
    const p = document.createElement('p'); p.className = 'fehl'; p.setAttribute('role', 'alert'); p.textContent = e.message;
    const z1 = $('#seite .zeile') || $('#pwform .btn'); z1.before(p); p.scrollIntoView({ block: 'nearest' });
  } finally { if (b) b.disabled = false; }
};
const eins = n => $(`[data-eins="${n}"][aria-pressed=true]`)?.dataset.wert ?? '', viele = n => $$(`[data-viele="${n}"][aria-pressed=true]`).map(e => e.dataset.wert);

document.addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b || !S0) return; const d = b.dataset;
  if (d.sicher && !b.classList.contains('frage')) { const alt = [...b.childNodes]; b.classList.add('frage'); b.replaceChildren(d.sicher); setTimeout(() => { if (b.isConnected) { b.classList.remove('frage'); b.replaceChildren(...alt); } }, 4000); return; }
  if (d.m) { MK[d.m]?.(d.w, b); return; }
  if (b.id == 'konto') { ecS = null; ecF = ''; waehle('konto'); ecHole(); }
  else if (d.s) geh(d.s);
  else if ('pause' in d) tu(() => api('POST', 'pause', { minuten: 0 }), 'Schutz eingeschaltet');
  else if (d.g) { grp = d.g; if (wahl != 'konto') wahl = null; alles(); }
  else if (d.f) { filt = d.f; wahl = null; ladeLog().then(alles, x => schlecht(x.message)); }
  else if (d.z) { zeit = +d.z; tu(async () => { }); }
  else if (d.si) { sicht = d.si; alles(); }
  else if (d.k) { hellK = hellK == d.k ? null : d.k; sicht = 'antwort'; alles(); }
  else if ('live' in d) { liveAn = !liveAn; alles(); }
  else if ('an' in d) { anp = !anp; alles(); $('[data-an]').focus(); }
  else if (d.fe) { felder.has(d.fe) ? felder.delete(d.fe) : felder.add(d.fe); merk.setze('felder', [...felder]); alles(); }
  else if (d.zf) { filt = d.zf; geh('log'); }
  else if (d.q) { grund = {}; waehle('q:' + d.q); }
  else if (d.d) { const x = ger(d.d); if (x?.neu && admin()) { if (seite != 'geraete') geh('geraete', 'f:' + d.d); else waehle('f:' + d.d); $('#fname')?.focus(); } else waehle(d.d); }
  else if (d.l) waehle(+d.l);
  else if ('zu' in d) schliesse();
  else if (d.ka) waehle('k:' + d.ka);
  // Geräte
  else if (d.gp) { const g = ger(d.gp), m = g.pause ? 0 : 60; tu(() => api('POST', `geraete/${g.id}/schutz`, { minuten: m }), g.name + ': ' + (m ? 'Schutz ist eine Stunde aus' : 'Schutz ist wieder an'), m ? () => api('POST', `geraete/${g.id}/schutz`, { minuten: 0 }) : null); }
  else if (d.gs) { const g = ger(d.gs), n = !g.gesperrt; tu(() => api('POST', `geraete/${g.id}/schutz`, { gesperrt: n }), g.name + ': ' + (n ? 'Internet gesperrt' : 'Internet erlaubt'), () => api('POST', `geraete/${g.id}/schutz`, { gesperrt: !n })); }
  else if ('gbearb' in d) { const w = wahl; if (seite != 'geraete') geh('geraete', 'f:' + w); else waehle('f:' + w); }
  else if ('gneu' in d) { waehle('neu'); $('#fname').focus(); }
  else if (d.gsave) inForm(() => api('PUT', 'geraete/' + encodeURIComponent(d.gsave), { name: $('#fname').value, symbol: eins('sy'), gruppe: eins('gr'), ips: $('#fips').value.split(',').map(x => x.trim()).filter(Boolean), mac: $('#fmac').value.trim(), ...($('#fmacs') ? { macs: $('#fmacs').value.split(',').map(x => x.trim()).filter(Boolean) } : {}) }), 'Gerät gespeichert');
  else if (d.gdel) inForm(() => api('DELETE', 'geraete/' + d.gdel), 'Gerät entfernt');

  else if (d.eins) $$(`[data-eins="${d.eins}"]`).forEach(x => x.setAttribute('aria-pressed', x == b));
  else if (d.viele) b.setAttribute('aria-pressed', b.getAttribute('aria-pressed') != 'true');
  // Freigaben
  else if (d.fr) tu(() => api('POST', 'frei', { domain: d.qq, minuten: +d.fr }), d.qq + (d.fr == '10' ? ' für 10 Minuten freigegeben' : ' dauerhaft freigegeben'), () => api('DELETE', 'frei/' + d.qq));
  else if (d.weg) { const f = S0.frei.find(x => x.domain == d.weg), m = zeitp(f?.bis) ? Math.max(1, Math.round((zeitp(f.bis) - Date.now()) / 6e4)) : 0; tu(() => api('DELETE', 'frei/' + d.weg), 'Freigabe zurückgenommen', () => api('POST', 'frei', { domain: d.weg, minuten: m })); }
  else if (d.frag) tu(() => api('POST', 'anfragen', { domain: d.frag, geraet: d.geraet }), 'Freigabe angefragt');
  else if (d.ja) tu(() => api('POST', 'anfragen/' + d.ja, { erlauben: true }), S0.anfragen.find(a => a.id == d.ja)?.art == 'zeit' ? 'Mehr Zeit gegeben.' : 'Freigegeben. Die Regel findest du unter „Regeln“.');
  else if (d.nein) tu(() => api('POST', 'anfragen/' + d.nein, { erlauben: false }), 'Anfrage abgelehnt');
  // Regeln
  else if ('nr' in d) neueRegel(d.nr ? { wer: [d.nr] } : {});
  else if (d.nk) neueRegel({ kat: [d.nk] });
  else if (d.nd) neueRegel({ tat: 'e', art: 'dom', dom: d.nd, wer: d.fuer ? ['d:' + d.fuer] : [] });
  else if (d.re) { const r = regeln.find(x => x.id == d.re); entw = structuredClone(r); fehler = ''; if (seite == 'regeln') waehle(r.id); else geh('regeln', r.id); }
  else if (d.ran) { const r = regeln.find(x => x.id == d.ran); if (entw?.id == r.id) entw.an = !r.an; tu(() => api('PUT', 'regeln', roh({ ...r, an: !r.an }))); }
  else if (d.et || d.ea || d.ek || d.ed || d.ew || d.ez || d.edt) {
    const x = entw; fehler = '';
    if (d.et) x.tat = d.et; if (d.ea) x.art = d.ea; if (d.ek) x.kat = x.kat.includes(d.ek) ? x.kat.filter(y => y != d.ek) : [...x.kat, d.ek]; if (d.ed) x.dienst = x.dienst.includes(d.ed) ? x.dienst.filter(y => y != d.ed) : [...x.dienst, d.ed]; if (d.ew) x.wer = umW(x.wer, d.ew); if (d.ez) [x.von, x.bis] = d.ez == '1' ? [x.von || '21:00', x.bis || '06:00'] : ['', ''];
    if (d.edt) { const t = x.tage?.length ? x.tage : TAGE.map((_, i) => i), n = t.includes(+d.edt) ? t.filter(y => y != d.edt) : [...t, +d.edt].sort(); x.tage = n.length == 7 ? [] : n.length ? n : t; }
    const s = $('#seite'), t = s.scrollTop, f = fokus(); rand(); s.scrollTop = t; if (f) $(f)?.focus({ preventScroll: true });
  }
  else if ('save' in d) {
    const x = entw; x.dom = x.dom.trim().toLowerCase();
    fehler = x.art == 'kat' ? wasL(x).length ? '' : 'Wähle mindestens einen Dienst oder eine Kategorie.' : x.dom ? '' : 'Gib eine Domain ein, zum Beispiel beispiel.de.';
    if (!fehler && !x.wer.length) fehler = 'Wähle, für wen die Regel gilt.'; if (!fehler && x.von && x.von == x.bis) fehler = 'Anfang und Ende müssen verschieden sein.';
    if (fehler) { rand(); $('.fehl').scrollIntoView({ block: 'nearest' }); $('[data-save]').focus(); } else inForm(() => api('PUT', 'regeln', roh(x)), 'Regel gespeichert, gilt ab sofort');
  }
  else if ('del' in d) { const alt = regeln.find(x => x.id == entw.id); entw = null; wahl = null; $('#seite').classList.remove('auf'); tu(() => api('DELETE', 'regeln/' + alt.id), 'Regel gelöscht', () => api('PUT', 'regeln', roh(alt))); }
  // Listen
  else if (d.lw) waehle(d.lw);
  else if (d.lz) geh('listen', d.lz);
  else if (d.li) { const l = S0.listen.find(x => x.id == d.li); tu(() => api('PUT', 'listen', { id: l.id, an: !l.an })); }
  else if (d.lk) { const l = S0.listen.find(x => x.id == wahl); tu(() => api('PUT', 'listen', { id: l.id, fuer: umW(l.fuer, d.lk) })); }
  else if (d.kn) tu(() => api('PUT', 'listen', { katalog: d.kn }), 'Liste hinzugefügt, sie wird jetzt geladen', () => api('DELETE', 'listen/' + d.kn));
  else if ('url' in d) kOffen.add('lk:' + REIGEN), tu(() => api('PUT', 'listen', { adresse: $('#lurl').value }), 'Liste hinzugefügt, sie wird jetzt geladen');
  else if (d.lweg) inForm(() => api('DELETE', 'listen/' + d.lweg), 'Liste entfernt');
  // Auflösung
  else if (d.mo) { const [f, r] = aufl(a => a.modus = MODI[+d.mo]); tu(f, 'Gilt ab sofort', r); }
  else if (d.anb) { const [f] = aufl(a => a.anbieter[+d.anb].an = !a.anbieter[+d.anb].an); tu(f); }
  else if (d.vor) { const [f] = aufl(a => a.anbieter.unshift(...a.anbieter.splice(+d.vor, 1))); tu(f); }
  else if (d.aweg) { const [f, r] = aufl(a => a.anbieter.splice(+d.aweg, 1)); tu(f, 'Anbieter entfernt', r); }

  // Benutzer
  else if ('bneu' in d) { waehle('neu'); $('#bname').focus(); }
  else if (d.b) waehle(d.b);
  else if (d.rolle) { $$('[data-rolle]').forEach(x => x.setAttribute('aria-checked', x == b)); nurRolle(); }
  else if ('bsave' in d) inForm(() => api('PUT', 'benutzer', { id: d.bsave, name: $('#bname').value, rolle: $('[data-rolle][aria-checked=true]').dataset.rolle, gruppen: viele('bg'), geraete: viele('bd'), passwort: $('#bpw').value }), 'Benutzer gespeichert');
  else if (d.bdel) inForm(() => api('DELETE', 'benutzer/' + d.bdel), 'Benutzer entfernt');
  else if ('ab' in d) api('POST', 'abmelden').then(() => location.reload(), x => schlecht(x.message));
  else if (d.zeig) { such = d.zeig; $('#such').value = such; filt = 'alle'; geh('log'); }
});

// Eingaben
let prT, suT;
async function pruefe() {
  const q = prD.trim(), g = prG, feld = () => $('#prerg');
  if (!q) { prE = ''; if (feld()) feld().innerHTML = ''; return; }
  try { const r = await api('GET', 'pruefen?' + new URLSearchParams({ geraet: g, domain: q })); if (q != prD.trim() || g != prG) return; prE = `<div class="erg ${r.blockiert ? 'b' : ''}">${I(r.blockiert ? 'stop' : 'ok')}<div><b>${esc(r.domain)} ist für ${esc(gname(g))} gerade ${r.blockiert ? 'blockiert' : 'erlaubt'}</b><div class="m">${esc(grundText(r.grund) || (r.kategorie ? 'Kategorie ' + r.kategorie + '. ' : '') + 'Gerade trifft keine Regel und keine Liste zu.')}</div></div></div>`; } catch (e) { prE = `<p class="m" style="margin-top:12px">${esc(e.message)}</p>`; }
  if (feld()) feld().innerHTML = prE;
}
document.addEventListener('input', e => {
  const t = e.target;
  if (mehrEingabe(t)) return;
  if (t.id == 'prd' || t.id == 'prg') { t.id == 'prd' ? prD = t.value : prG = t.value; clearTimeout(prT); prT = setTimeout(pruefe, 300); return; }
  if (t.id == 'such') {
    such = t.value; if (wahl != 'konto' && FILTERT.includes(seite)) wahl = null;
    if (seite == 'dienste' || seite == 'listen') { rZu.clear(); alles(); return; }
    if (seite != 'log' && seite != 'geraete') { treffer(); return; }
    clearTimeout(suT); if (seite == 'log') suT = setTimeout(() => ladeLog().then(alles, x => schlecht(x.message)), 250); else alles(); return;
  }
  if (t.id == 'edom') entw.dom = t.value; else if (t.id == 'evon') entw.von = t.value || entw.von; else if (t.id == 'ebis') entw.bis = t.value || entw.bis; else return;
  $('#esatz').innerHTML = satz(entw);
});
const zeigStd = e => { const b = e.target.closest?.('[data-t]'); if (b && !b.disabled) $('#lese').textContent = b.dataset.t; };
$('#haupt').addEventListener('pointerover', zeigStd); $('#haupt').addEventListener('focusin', zeigStd);
document.addEventListener('keydown', e => { if (e.key != 'Escape' || !S0) return; if (navAuf) { navAuf = false; nav(); $('.nmehr')?.focus(); } else if (wahl !== null) schliesse(); });
document.addEventListener('pointerdown', e => { if (navAuf && !e.target.closest('#nav')) { navAuf = false; nav(); } });
$('#mond').onclick = () => { dunkelSetze(!document.documentElement.classList.contains('dunkel')); if (wahl == 'konto') rand(); else if (seite == 'einst') alles(); };

// Anmeldung und Einrichtung
function tor(art, name = '') {
  const neu = art == 'einrichten', t = $('#tor'); S0 = null; $('#app').hidden = true; t.hidden = false;
  const zeile = l => `<div>${l.map(x => `<i class="${x[1] || ''}" style="width:${x[0]}%">${x[1] == 'h' ? 'AD' : ''}</i>`).join('')}</div>`;
  t.innerHTML = `<form id="torform" ${neu ? 'data-neu' : ''}><div class="marke">${$('#kopf .marke').innerHTML}</div><h1>${neu ? 'Server einrichten' : 'Anmelden'}</h1><p class="m">${neu ? 'Lege das erste Konto an. Es darf alles einstellen.' : 'Mit deinem Konto auf diesem Server.'}</p><label class="lab">Name<input class="feld" id="tn" value="${esc(name)}" autocomplete="username" maxlength="60" required></label><label class="lab">Passwort${neu ? ', mindestens 8 Zeichen' : ''}<input class="feld" id="tp" type="password" autocomplete="${neu ? 'new-password' : 'current-password'}" ${neu ? 'minlength="8"' : ''} required></label><div id="tcb" hidden><label class="lab">Einmalcode aus deiner App<input class="feld" id="tc" inputmode="numeric" autocomplete="one-time-code" spellcheck="false"></label><p class="m s">Handy nicht da? Ein Notfallcode geht auch.</p></div><p class="fehl" id="tf" role="alert" hidden></p><button class="btn h">${neu ? 'Konto anlegen' : 'Anmelden'}</button>${sprKnoepfe()}</form>
<div class="torb" aria-hidden="true"><p>Ein Sturm gegen Werbung. Ruhe auf allen Geräten.</p><div class="torw">${[[[22], [9, 'h'], [31], [14]], [[12], [26], [7, 'h'], [18, 't']], [[34], [11], [20], [8, 'h']], [[9, 'h'], [24, 't'], [16], [27]], [[28], [15], [9, 'h'], [21]]].map(zeile).join('')}</div></div>`;
  $(name ? '#tp' : '#tn').focus();
}
document.addEventListener('submit', async e => {
  e.preventDefault();
  if (e.target.id != 'pwform' && e.target.id != 'torform') return;
  if (e.target.id == 'pwform') { inForm(() => api('POST', 'passwort', { alt: $('#palt').value, neu: $('#pneu').value }), 'Passwort geändert'); return; }
  const b = $('#torform .btn'), f = $('#tf'), neu = 'neu' in $('#torform').dataset; b.disabled = true; f.hidden = true;
  try {
    const r = await api('POST', neu ? 'einrichten' : 'anmelden', { name: $('#tn').value, passwort: $('#tp').value, ...($('#tc').value.trim() ? { code: $('#tc').value.trim() } : {}) });
    if (r?.code_noetig) { $('#tcb').hidden = false; $('#tc').required = true; $('#tc').focus(); return; }
    await beginne();
  } catch (x) { f.textContent = x.message || 'Das hat nicht geklappt.'; f.hidden = false; } finally { b.disabled = false; }
});
async function beginne() {
  await lade(); LV = gast() ? [] : await api('GET', 'protokoll?n=40');
  if (admin() && !S0.eingerichtet && !S0.verbund.folgt) { assistent(); return; }
  zeigApp(); ladeMeld(); ladeCheck();
}
function zeigApp() {
  seite = 'start'; wahl = null; $('#tor').hidden = true; $('#tor').innerHTML = ''; $('#app').hidden = false; $('#seite').classList.remove('auf'); const h = location.hash; alles(); if (h.length > 1) vonWeg(h); if (seite == 'start') dtOeffne();
}

// Regelmäßig auffrischen, aber nie jemandem beim Tippen dazwischenfunken
const beschaeftigt = () => form || $('#app').hidden || document.hidden || !S0 || $('.frage') || document.activeElement?.matches('#haupt select,#seite select,#nav select') || $$('#haupt input,#haupt textarea,#seite input,#seite textarea').some(e => e.id != 'prd' && e.value != e.defaultValue);
setInterval(async () => { if (beschaeftigt()) return; try { await lade(); ohneNetz = false; if (!beschaeftigt()) alles(true); if ($('#sag').dataset.stoer) { $('#sag').hidden = true; delete $('#sag').dataset.stoer; } } catch (e) { if (S0 && e.message && !$('#app').hidden) { ohneNetz = true; nav(true); } if (S0 && e.message && seite != 'server') { schlecht(e.message); $('#sag').dataset.stoer = 1; } } }, 10000); // die Serverseite zeigt Störungen selbst
async function stromHolen() {
  const s = $('#strom'); if (!liveAn || !s || !S0 || document.hidden || s.matches(':hover,:focus-within')) return;
  try {
    const l = await api('GET', 'protokoll?n=40&nach=' + (LV[0]?.nr || 0)), t = $('#strom'); if (!l.length || !t) return;
    const alt = LV[0]?.nr || 0; LV = [...l, ...LV].slice(0, 80); t.innerHTML = lvz().map(x => lz(x, x.nr > alt)).join('');
  } catch { /* der große Abruf meldet Störungen */ }
}

const dunkelSetze = w => { merk.setze('dunkel', w); document.documentElement.classList.toggle('dunkel', w == 'auto' ? matchMedia('(prefers-color-scheme:dark)').matches : w); };
matchMedia('(prefers-color-scheme:dark)').addEventListener('change', () => { if (merk.lies('dunkel', true) == 'auto') dunkelSetze('auto'); });
dunkelSetze(merk.lies('dunkel', true));
document.addEventListener('change', e => { if (e.target.id == 'sprw') sprSetze(e.target.value); if (e.target.id == 'dunw') dunkelSetze({ auto: 'auto', hell: false, dunkel: true }[e.target.value]); });
// Ruft mehr.js auf, sobald alle Teile da sind.
const los = () => sprBereit.then(() => api('GET', 'ich')).then(i => i.angemeldet ? beginne() : tor(i.eingerichtet ? 'anmelden' : 'einrichten')).catch(e => { tor('anmelden'); const f = $('#tf'); f.textContent = e.message; f.hidden = false; });
