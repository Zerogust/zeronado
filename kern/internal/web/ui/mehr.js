'use strict';
// Ergänzt app.js um Protokoll, Gruppen, Dienste, Listen, Auflösung, Netzwerk,
// Server, Einstellungen, KI und die Ersteinrichtung. Knöpfe mit data-m rufen MK.

let logTag = '', tempo = merk.lies('tempo', 2), taktT, leerlauf = 0, NW = null, dz = 'alle', edS = '', gName = '', einT = 'allg';
let kvFrage = '', kvText = '', neuKey = '', neuCode = '', kiT = {}, kiV = [], kiLauf = false, kiM = [], sichD = null, AS = null;
const E0 = () => S0.einstellungen, enc = encodeURIComponent;
const SELBST = d => d.id == '127.0.0.1' || d.id == '::1';

// Bausteine
const ez = (t, x, r = '', a = '') => `<div class="ez" ${a}><div style="min-width:0"><b>${t}</b>${x ? `<div class="m s">${x}</div>` : ''}</div>${r}</div>`;
const sw = (an, m, w, t) => `<button class="sw" role="switch" aria-checked="${!!an}" aria-label="${esc(t)}" data-m="${m}" data-w="${esc(w)}"></button>`;
const optl = (l, v) => l.map(o => `<option value="${esc(o[0])}" ${String(o[0]) == String(v) ? 'selected' : ''}>${esc(o[1])}</option>`).join('');
const holeE = p => p.split('.').reduce((o, k) => o[k], E0());
const teilE = (p, w) => { const [a, b] = p.split('.'); return b ? { [a]: { [b]: w } } : { [a]: w }; };
async function setzeE(p, w, text = 'Gespeichert', feld) {
  const alt = holeE(p);
  if (!await tu(() => api('PUT', 'einstellungen', teilE(p, w)), text, () => api('PUT', 'einstellungen', teilE(p, alt))) && feld?.tagName != 'INPUT') alles(); // Getipptes bleibt zum Ausbessern stehen
}
const schalter = (p, t, x) => ez(t, x, sw(holeE(p), 'ean', p, t));
const auswahl = (p, t, x, l) => ez(t, x, `<select class="feld kurz" data-e="${p}" aria-label="${esc(t)}">${optl(l, holeE(p))}</select>`);
const eingabe = (p, t, x, ph) => ez(t, x, `<input class="feld kurz" data-e="${p}" value="${esc(holeE(p))}" placeholder="${esc(ph)}" aria-label="${esc(t)}" autocomplete="off" spellcheck="false">`);
const mitListe = (l, v, t) => l.some(x => x[0] == v) ? l : [...l, [v, t(v)]];
const mitPort = (t, p) => { t = t.trim(); return !t ? '' : /^\[.*\]:\d+$|^[\d.]+:\d+$/.test(t) ? t : t.includes(':') ? `[${t.replace(/[[\]]/g, '')}]:${p}` : t + ':' + p; };
const kopBox = (t, l) => `<div class="kop"><code aria-label="${esc(l)}">${esc(t)}</code><button class="btn" data-m="kop" data-w="${esc(t)}">Kopieren</button></div>`;
const neuBanner = () => ''
  + (S0.neustart ? `<div class="hold rahmen quer"><span>Einige Änderungen gelten erst nach einem Neustart. ${S0.neustart_moeglich ? 'Er dauert wenige Sekunden.' : 'Beende dafür das Programm auf dem Server und starte es wieder.'}</span>${S0.neustart_moeglich ? '<button class="btn" data-m="neustart">Jetzt neu starten</button>' : ''}</div>` : '');
const netz4 = p => {
  const [a, b] = String(p).split('/'), n = +b; if (!/^\d+(\.\d+){3}$/.test(a) || a.startsWith('127.') || a.startsWith('169.254.') || n > 30) return null;
  const g = 2 ** (32 - n), s = Math.floor(a.split('.').reduce((x, y) => x * 256 + +y, 0) / g) * g, t = v => [24, 16, 8, 0].map(i => Math.floor(v / 2 ** i) % 256).join('.');
  return { ip: a, bereich: t(s) + '/' + n, von: t(s + (g >= 256 ? 100 : 2)), bis: t(s + (g >= 256 ? 200 : g - 2)) };
};

// Live-Protokoll
const TEMPO = [[1, 'Jede Sekunde'], [2, 'Alle 2 Sekunden'], [5, 'Alle 5 Sekunden'], [10, 'Alle 10 Sekunden'], [30, 'Alle 30 Sekunden']];
const tempoWahl = () => `<div class="tempo"><select class="feld" data-tempo aria-label="Wie oft neue Anfragen erscheinen" ${liveAn ? '' : 'disabled'}>${optl(TEMPO, tempo)}</select><button class="btn" data-live>${I(liveAn ? 'pause' : 'play')}${liveAn ? 'Anhalten' : 'Fortsetzen'}</button></div>`;
function takt() { clearTimeout(taktT); taktT = setTimeout(async () => { try { await stromHolen(); await logHolen(); } finally { takt(); } }, tempo * 1000); }

// Dienste
const dienstBild = d => d.bild ? (u => `<span class="db" style="--f:${kf(d.kategorie)};-webkit-mask-image:${u};mask-image:${u}"></span>`)(`url(api/dienstbild/${enc(d.name).replace(/[!'()*]/g, c => '%' + c.charCodeAt(0).toString(16))})`) : FI(KATS[d.kategorie] || 'globe', kf(d.kategorie));
const BELIEBT = ['YouTube', 'Netflix', 'Disney+', 'Amazon Prime Video', 'WOW', 'Twitch', 'TikTok', 'Instagram', 'Snapchat', 'Facebook', 'WhatsApp', 'Discord', 'Roblox', 'Minecraft', 'Fortnite', 'Steam', 'Spotify', 'ChatGPT'];
const rang = d => BELIEBT.indexOf(d.name) + 1 || 99;
// Womit man eine Kategorie auch findet, wenn sie anders heißt
const KSYN = { 'Werbung und Tracking': 'reklame anzeigen ads tracker inapp in-app statistik messung', Pornografie: 'porno pornos sex erotik nicht jugendfrei erwachsene nsfw xxx', Streaming: 'video filme serien fernsehen musik', 'Social Media': 'soziale netzwerke', Spiele: 'games gaming', Dating: 'partnersuche', 'Glücksspiel': 'casino wetten lotto', 'VPN und Privatsphäre': 'umgehung tunnel', 'Proxy und Tor': 'umgehung darknet webproxy tunnel', 'Fremdes DNS': 'umgehung doh dot privates sicheres verschlüsseltes', Einkaufen: 'shopping', KI: 'chatbot künstliche intelligenz', Messenger: 'nachrichten chat', Lernen: 'schule' };
KSYN['Nicht jugendfrei'] = KSYN.Pornografie;
const katPasst = (k, q) => k.toLowerCase().includes(q) || trT(k).toLowerCase().includes(q) || (' ' + (KSYN[k] || '')).includes(' ' + q);
// Unter diesen Namen kennt man einen Dienst auch.
const DSYN = { 'Epic Games': 'fortnite rocket league fall guys', Supercell: 'brawl stars clash of clans royale', HoYoverse: 'genshin impact', Xbox: 'microsoft game pass', 'Prime Video': 'amazon', 'X (Twitter)': 'twitter', X: 'twitter', Facebook: 'meta', Instagram: 'meta', ChatGPT: 'openai', Claude: 'anthropic', Gemini: 'google ki' };
const dienstPasst = (d, q) => d.name.toLowerCase().includes(q) || (' ' + (DSYN[d.name] || '')).includes(' ' + q) || katPasst(d.kategorie, q);
const dienstChips = e => {
  const q = edS.trim().toLowerCase(), kenn = n => S0.dienste.find(d => d.name == n) || { name: n };
  const l = [...new Set([...e.dienst, ...S0.dienste.filter(d => q ? dienstPasst(d, q) : BELIEBT.includes(d.name)).map(d => d.name)])];
  const ks = q ? (S0.kategorien || []).filter(k => katPasst(k, q)) : [];
  return ks.map(k => `<button data-ek="${esc(k)}" aria-pressed="${e.kat.includes(k)}">${FI(KATS[k] || 'globe', kf(k))}Alles aus ${esc(k)}</button>`).join('') + l.slice(0, 60).map(n => `<button data-ed="${esc(n)}" aria-pressed="${e.dienst.includes(n)}">${dienstBild(kenn(n))}${esc(n)}</button>`).join('') || '<span class="m">Diesen Dienst gibt es hier nicht. Nimm stattdessen seine Domain.</span>';
};
const dienstWahl = e => `<h4>Einzelne Dienste</h4><input class="feld" id="edsuche" value="${esc(edS)}" placeholder="Unter ${S0.dienste.length} Diensten suchen" aria-label="Dienst suchen" autocomplete="off" spellcheck="false" style="margin-bottom:8px"><div class="ch" id="edl">${dienstChips(e)}</div>`;
const kette = w => { if (w == 'alle') return ['alle']; if (w[0] != 'd') return [w, 'alle']; const d = ger(w.slice(2)); return [w, d?.g && 'g:' + d.g, d?.netz && 'n:' + d.netz, 'alle'].filter(Boolean); };
// Dieselbe Reihenfolge wie auf dem Server: genauere Stufe, Dienst vor Kategorie, Erlauben vor Blockieren.
const regelWirkt = (w, k, name, l = regeln) => {
  for (const s of kette(w)) {
    const r = l.filter(x => x.an && x.art == 'kat' && !zeitweise(x) && x.wer.includes(s));
    for (const p of [name ? r.filter(x => x.dienst.includes(name)) : [], r.filter(x => x.kat.includes(k))]) { const t = p.find(x => x.tat == 'e') || p[0]; if (t) return { b: t.tat == 'b', s }; }
  }
  return { b: false };
};
// Ist für ein Ziel alles zu, gilt auch das als gesperrt, was keine Regel erlaubt.
const wirkt = (w, k, name, l = regeln) => {
  const x = regelWirkt(w, k, name, l), nur = x.b || x.s ? '' : kGilt(kInfo('nur_erlaubt'), w);
  return nur ? { b: true, s: nur } : x;
};
async function schalteDienst(w, k, name, b) {
  const l = structuredClone(regeln), ds = S0.dienste.filter(d => d.kategorie == k).map(d => d.name);
  const mein = t => l.filter(r => r.an && r.aend && !r.andere && r.tat == t && r.art == 'kat' && !zeitweise(r) && r.wer.length == 1 && r.wer[0] == w);
  const passt = r => name ? r.dienst.includes(name) : r.kat.includes(k) || r.dienst.some(x => ds.includes(x));
  // Gilt eine Regel für mehrere, bekommt dieses Ziel seine eigene. Die anderen behalten ihre.
  l.filter(r => r.an && r.aend && !r.andere && r.art == 'kat' && !zeitweise(r) && r.wer.length > 1 && r.wer.includes(w) && passt(r) && (r.tat == 'e') == b).forEach(r => { r.wer = r.wer.filter(x => x != w); l.push({ ...structuredClone(r), id: '', wer: [w] }); });
  // Für eine ganze Kategorie werden auch Ausnahmen überflüssig, die dasselbe sagen.
  [...mein(b ? 'e' : 'b'), ...(name ? [] : mein(b ? 'b' : 'e'))].forEach(r => { if (name) r.dienst = r.dienst.filter(x => x != name); else { r.kat = r.kat.filter(x => x != k); r.dienst = r.dienst.filter(x => !ds.includes(x)); } });
  if ((name ? [name] : ['', ...ds]).some(n => wirkt(w, k, n, l).b != b)) {
    let r = mein(b ? 'b' : 'e')[0];
    if (!r) l.push(r = { id: '', tat: b ? 'b' : 'e', art: 'kat', kat: [], dienst: [], dom: '', wer: [w], von: '', bis: '', an: true });
    name ? r.dienst.push(name) : r.kat.push(k);
  }
  for (const r of l) {
    if (r.id && JSON.stringify(r) == JSON.stringify(regeln.find(x => x.id == r.id))) continue;
    if (wasL(r).length) await api('PUT', 'regeln', roh(r)); else if (r.id) await api('DELETE', 'regeln/' + r.id);
  }
}
const dienstZiele = () => [...(admin() ? [['alle', 'Alle Geräte']] : []), ...S0.gruppen.map(g => ['g:' + g.id, 'Gruppe ' + g.name]), ...(admin() ? S0.netze.map(n => ['n:' + n.id, 'Netz ' + n.name]) : []), ...D.filter(d => !d.neu && !SELBST(d)).map(d => ['d:' + d.id, d.name])];

// Geräte
const GRAD = ['', 'nur eine Vermutung', 'wahrscheinlich', 'sicher'];
const ARTEN = ['phone', 'tablet', 'laptop', 'tv', 'game', 'bulb', 'temp', 'robo', 'bell', 'cam', 'print', 'disk'];
const erkanntText = d => { const k = d.erkannt; if (!k || !(k.art || k.hersteller || k.mac)) return ''; return `<div class="ab"><h3>Automatisch erkannt</h3>${k.art ? `<div class="pr"><span>Art</span><span>${GNAME[k.art] || esc(k.art)}${GRAD[k.sicher] ? ', ' + GRAD[k.sicher] : ''}</span></div>` : ''}${k.hersteller ? `<div class="pr"><span>Hersteller</span><span>${esc(k.hersteller)}</span></div>` : ''}${k.mac ? `<div class="pr"><span>MAC-Adresse</span><span class="num">${esc(k.mac)}</span></div>` : ''}${k.grund ? `<p class="m s">${esc(k.grund)}</p>` : ''}</div>`; };
const gruppeWahl = d => `<div class="ab"><h3>Gruppe</h3><div class="ch">${[['', 'Automatisch'], ['-', 'Keine'], ...S0.gruppen.map(g => [g.id, g.name])].map(g => `<button data-m="gz" data-w="${esc(g[0])}" aria-pressed="${g[0] == (d.gruppe_fest || '')}">${GF[g[0]] ? FI('leute', GF[g[0]]) : ''}${esc(g[1])}</button>`).join('')}</div>${d.automatisch ? `<p class="m s" style="margin-top:6px">Automatisch der Gruppe ${esc(G[d.g])} zugeordnet.</p>` : ''}</div>`;
const autoText = g => [...S0.netze.filter(n => n.gruppe == g.id).map(n => 'Netz ' + esc(n.name)), ...Object.entries(E0().erkennung.gruppen || {}).filter(x => x[1] == g.id).map(x => 'alle Geräte der Art ' + GNAME[x[0]])];
const gruppeForm = g => {
  const chip = (n, w, an, t, sy, c) => `<button data-viele="${n}" data-wert="${esc(w)}" aria-pressed="${an}">${FI(sy, c)}${t}</button>`;
  return `<div class="kd" data-form><div><h2>${g.id ? 'Gruppe ändern' : 'Neue Gruppe'}</h2></div>${zu}</div>
<label class="lab">Name<input class="feld" id="gname" value="${esc(g.name || gName)}" maxlength="60" placeholder="Zum Beispiel Teenager" autocomplete="off"></label>
<div class="ab"><h3>Geräte</h3><div class="ch">${D.filter(d => !SELBST(d)).map(d => chip('gd', d.id, !!g.id && d.gruppe_fest == g.id, esc(d.name) + (d.g && d.g != g.id ? ` <small class="m">jetzt ${esc(G[d.g])}</small>` : ''), d.sy, gfarbe(d))).join('') || '<span class="m">Noch keine Geräte bekannt.</span>'}</div></div>
<div class="ab"><h3>Automatisch nach Netz</h3>${S0.netze.length ? `<div class="ch">${S0.netze.map(n => chip('gn', n.id, !!g.id && n.gruppe == g.id, esc(n.name), 'netz', 'var(--c1)')).join('')}</div>` : '<p class="m">Lege unter „Netzwerk“ ein Netz oder VLAN an, dann kannst du es hier wählen.</p>'}</div>
<div class="ab"><h3>Automatisch nach Geräteart</h3><div class="ch">${ARTEN.map(a => chip('ga', a, !!g.id && E0().erkennung.gruppen?.[a] == g.id, GNAME[a], a, 'var(--c1)')).join('')}</div><p class="m s" style="margin-top:7px">Neue Geräte landen dann von selbst hier. Was du von Hand zuordnest, geht vor.${E0().erkennung.an ? '' : ' Die Geräteerkennung ist gerade ausgeschaltet.'}</p></div>
${g.id ? `<div class="ab"><h3>Regeln für diese Gruppe</h3>${regelKlein(regeln.filter(r => r.wer.includes('g:' + g.id)), 'Noch keine.')}<button class="lk" data-m="dfuer" data-w="g:${esc(g.id)}">Dienste erlauben oder blockieren</button></div>` : ''}${fehlz()}
<div class="zeile"><button class="btn h" data-m="gsp" data-w="${esc(g.id || '')}">Speichern</button>${g.id ? `<button class="btn rot" style="flex:none" data-m="gweg" data-w="${esc(g.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>` : ''}</div>`;
};

// Netzwerk
async function ladeNetz() { try { NW = await api('GET', 'netzwerk'); if (seite == 'netz' && !form) alles(); } catch (e) { if (e.message) schlecht(e.message); } }
const gefunden = () => (NW?.schnittstellen || []).flatMap(s => s.adressen.map(a => ({ ...netz4(a), s: s.name }))).filter(n => n.bereich);
const netzForm = n => {
  const v = netz4(n.bereich || ''), d = n.dhcp || {};
  return `<div class="kd" data-form><div><h2>${n.id ? 'Netz ändern' : 'Neues Netz'}</h2></div>${zu}</div>
<label class="lab">Name<input class="feld" id="nname" value="${esc(n.name || '')}" placeholder="Gäste-WLAN" maxlength="60" autocomplete="off"></label>
<label class="lab">Bereich<input class="feld" id="nber" value="${esc(n.bereich || '')}" placeholder="192.168.20.0/24" autocomplete="off" spellcheck="false"></label>
<label class="lab">VLAN-Nummer, leer lassen ohne VLAN<input class="feld" id="nvlan" inputmode="numeric" value="${n.vlan || ''}" placeholder="20" autocomplete="off"></label>
<label class="lab">Geräte aus diesem Netz gehören zu<select class="feld" id="ngr">${optl([['', 'Keiner Gruppe'], ...S0.gruppen.map(g => [g.id, g.name])], n.gruppe || '')}</select></label>
<div class="ab"><div class="ez" style="border:0;padding:0 0 8px"><div><b>DHCP-Server</b><div class="m s">Verteilt in diesem Netz Adressen und trägt sich selbst als DNS-Server ein.</div></div>${sw(d.an, 'ndh', '', 'DHCP-Server')}</div>
<div id="ndhf" ${d.an ? '' : 'hidden'}><p class="hold">Schalte vorher den DHCP-Server im Router aus. Zwei im selben Netz stören sich.</p><div class="paar"><label class="lab">Erste Adresse<input class="feld" id="nvon" value="${esc(d.von || v?.von || '')}" autocomplete="off"></label><label class="lab">Letzte Adresse<input class="feld" id="nbis" value="${esc(d.bis || v?.bis || '')}" autocomplete="off"></label><label class="lab">Adresse des Routers<input class="feld" id="ngw" value="${esc(d.gateway || '')}" placeholder="192.168.20.1" autocomplete="off"></label><label class="lab">Gültig in Stunden<input class="feld" id="nstd" inputmode="numeric" value="${d.stunden || 24}"></label></div></div></div>${fehlz()}
<div class="zeile"><button class="btn h" data-m="nsp" data-w="${esc(n.id || '')}">Speichern</button>${n.id ? `<button class="btn rot" style="flex:none" data-m="nweg" data-w="${esc(n.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>` : ''}</div>`;
};

// KI
const kiVorRand = () => `<div class="kd" data-form><div><h2>Das wird gesendet</h2></div>${zu}</div><label class="lab">Deine Frage<textarea class="feld" id="kvfrage" rows="3" maxlength="2000">${esc(kvFrage)}</textarea></label><button class="btn" data-m="kvor" style="width:100%">Anzeigen, nicht senden</button><p class="m s" style="margin:12px 0">${S0.ki_einstellung.anonym ? 'Bekannte Namen sind ersetzt, alles andere in deiner Frage geht wörtlich mit.' : 'Gerade gehen deine echten Namen mit.'}</p>${kvText ? `<pre class="kvt" tabindex="0" aria-label="Wörtlicher Text">${esc(kvText)}</pre>` : ''}`;
const kiKnopf = q => !admin() || !S0.ki || !S0.ki_einstellung.erklaeren ? '' : kiT[q] ? `<div class="erk"><div class="q2">${I('spark')}Erklärung der KI</div><p>${esc(kiT[q])}</p></div>` : `<button class="btn" data-m="erkl" data-w="${esc(q)}" style="width:100%;margin-bottom:9px">${I('spark')}Von der KI erklären lassen</button>`;

const kiSch = (k, t, x) => ez(t, x, sw(S0.ki_einstellung[k], 'kif', k, t));
const stehtMehr = w => {
  if (!admin()) return;
  ckSteht(w); upSteht(w);
  if (S0.pflege_offen) w(2, 'spark', zahlw(S0.pflege_offen, 'Vorschlag', 'Vorschläge') + ' für deine Listen', 'Die KI hat Domains gefunden, die du sperren oder freigeben kannst.', '<button class="lk" data-m="pfauf">Ansehen</button>');
  if (S0.neustart) w(1, 'server', 'Neustart nötig', 'Einige Änderungen gelten erst danach.', S0.neustart_moeglich ? '<button class="lk" data-m="neustart">Jetzt neu starten</button>' : '');
  const f = S0.verbund.folgt; if (f?.fehler) w(1, 'server', 'Hauptserver nicht erreichbar', 'Der letzte Stand gilt hier weiter.', '<button class="lk" data-s="server">Ansehen</button>');
  S0.verbund.neben.filter(n => zeitp(n.zuletzt) && Date.now() - zeitp(n.zuletzt) > 12e4).forEach(n => w(1, 'server', esc(n.meldung.name || 'Zweiter Server') + ' meldet sich nicht', 'Zuletzt ' + wann1(zeitp(n.zuletzt)) + '.', '<button class="lk" data-s="server">Ansehen</button>'));
};

function mehrRand() {
  if (seite == 'gruppen') return wahl ? gruppeForm(S0.gruppen.find(g => g.id == wahl) || {}) : '<h2>Wozu Gruppen?</h2><p class="m" style="margin-top:6px">Eine Regel oder Liste gilt dann für mehrere Geräte auf einmal. Tippe eine Gruppe an, um Geräte zuzuordnen.</p>';
  if (seite == 'netz' && wahl) return netzForm(S0.netze.find(n => n.id == wahl) || (wahl.startsWith('neu:') ? { bereich: wahl.slice(4) } : {}));
  if ((seite == 'einst' || seite == 'ki') && wahl == 'kiv') return kiVorRand();
  if (seite == 'listen' && wahl == 'pfv') return pfVorRand();
  const zr = zRand(); if (zr) return zr;
  if (seite == 'einst' && wahl == 'ki') return `<div class="kd" data-form><div><h2>KI anbinden</h2></div>${zu}</div>${kiFelder(S0.ki_einstellung, AS?.kart || kiArt(S0.ki_einstellung))}${fehlz()}<div class="zeile"><button class="btn h" data-m="kisp">${S0.ki ? 'Speichern' : 'Einschalten'}</button></div>`;
  if (seite == 'dienste') return `<h2>${esc(gross(wname(dz)))}</h2><p class="m" style="margin:6px 0 18px">Schalte einen Dienst ein, um ihn zu blockieren, und aus, um ihn wieder zu erlauben. Es gilt sofort.</p><div class="ab"><h3>Regeln, die hier gelten</h3>${regelKlein(regeln.filter(r => r.wer.some(w => kette(dz).includes(w))), 'Noch keine.')}</div><div class="ab"><h3>Woran ein Dienst erkannt wird</h3><p class="m">An seinen Domains. Ports helfen nicht, fast alles läuft über denselben. Eine amtliche Liste gibt es nicht. Die Zuordnung stammt aus dem offenen Katalog von AdGuard und wird täglich geladen, deutsche Dienste sind ergänzt.</p></div>`;
}

Object.assign(S, {
  meld: () => meldSeite(),

  log: () => logSeite(),

  gruppen() {
    const ohne = D.filter(d => !d.g && !SELBST(d)), chip = d => `<button data-d="${esc(d.id)}">${FI(d.sy, gfarbe(d))}${esc(d.name)}</button>`;
    const vor = ['Kinder', 'Teenager', 'Eltern', 'Gäste', 'Smart Home', 'Fernseher', 'Arbeit'].filter(v => !S0.gruppen.some(g => g.name.toLowerCase() == v.toLowerCase()));
    return `<div class="titel"><h1>Gruppen</h1><button class="btn h" data-m="gneu" data-w="">Neue Gruppe</button></div>${neuBanner()}<div class="liste grl">${S0.gruppen.map(g => {
      const l = D.filter(d => d.g == g.id), au = autoText(g);
      return `<section class="gkarte ${wahl == g.id ? 'on' : ''}"><div class="gkopf">${FT('leute', GF[g.id])}<div><h2>${esc(g.name)}</h2><span class="m s">${zahlw(l.length, 'Gerät', 'Geräte')}${au.length ? ', automatisch: ' + und(au) : ''}</span></div><button class="btn" data-m="gauf" data-w="${esc(g.id)}">Geräte zuordnen</button></div>${l.length ? `<div class="ch">${l.map(chip).join('')}</div>` : ''}</section>`;
    }).join('') || '<p class="leer da">Noch keine Gruppe.</p>'}</div>
${ohne.length ? `<div class="ein"><h2>Noch ohne Gruppe</h2><p class="m" style="margin-bottom:10px">Tippe ein Gerät an, um es zuzuordnen.</p><div class="ch">${ohne.map(chip).join('')}</div></div>` : ''}
${vor.length ? `<div class="ein"${ohne.length ? ' style="padding-top:0"' : ''}><h2>Schnell anlegen</h2><div class="ch">${vor.map(v => `<button data-m="gneu" data-w="${v}">${I('plus')}${v}</button>`).join('')}</div></div>` : ''}`;
  },

  dienste: () => dienstSeite(),
  listen: () => listSeite(),

  aufl: () => `<div class="titel"><h1>Auflösung</h1></div>${neuBanner()}<div class="wahl" role="radiogroup" aria-label="Auflösung">${MODT.map((m, i) => { const an = S0.aufloesung.modus == MODI[i]; return `<button role="radio" aria-checked="${an}" class="${an ? 'on' : ''}" data-mo="${i}"><span class="ra"></span><span><b>${m[0]}</b><br><span class="m">${i == 2 && an && S0.aufloesung.schnell ? SCHNELL[2] : m[1]}</span></span></button>`; }).join('')}</div>${dtTeil(['selbst', 'anbieter'], 'Antworten die DNS-Server?', 'Fragt jeden zweimal nach der Endung de und misst die zweite Antwort. Über deine Geräte verrät das nichts.')}${reserve()}
<div class="ein"><h2>Absicherung</h2>${schalter('dns.dnssec', 'Antworten prüfen (DNSSEC)', 'Weist beim eigenen Auflösen gefälschte Antworten signierter Domains ab.')}<p class="m s" style="margin-top:10px">Immer eingeschaltet: Jeder Server erfährt beim eigenen Auflösen nur den Teil des Namens, den er braucht. Häufige Domains werden erneuert, bevor sie ablaufen.</p></div>${spTeil()}`,

  netz() {
    const d = E0().dns, neu = gefunden().filter(n => !S0.netze.some(x => x.bereich == n.bereich)), v = NW?.vergaben || [];
    return `<div class="titel"><h1>Netzwerk</h1><button class="btn h" data-m="nneu" data-w="neu">Netz oder VLAN hinzufügen</button></div>${neuBanner()}
<div class="ein" style="padding-top:0"><h2>Netze und VLANs</h2><p class="m">Für jedes Netz kannst du eigene Regeln, eine Gruppe und einen DHCP-Server festlegen.</p>${S0.netze.map(n => ez(esc(n.name), `<span class="num">${esc(n.bereich)}</span>${n.vlan ? ', VLAN ' + n.vlan : ''}${n.gruppe ? ', Gruppe ' + esc(G[n.gruppe]) : ''}${n.dhcp?.an ? `, verteilt ${esc(n.dhcp.von)} bis ${esc(n.dhcp.bis)}` : ''}`, `<button class="btn" data-m="nneu" data-w="${esc(n.id)}">Ändern</button>`)).join('')}${neu.map(n => ez('Gefunden: ' + esc(n.bereich), `Dieser Server hat dort die Adresse ${esc(n.ip)} an ${esc(n.s)}`, `<button class="btn" data-m="nneu" data-w="neu:${esc(n.bereich)}">Übernehmen</button>`)).join('')}
<p class="m s" style="margin-top:12px">VLANs legst du im Router oder Switch an. Regeln greifen, sobald Geräte aus dem VLAN diesen Server fragen. Soll er dort auch Adressen verteilen, braucht er einen eigenen Netzwerkanschluss in dem VLAN.</p></div>
<div class="ein" style="padding-top:0"><h2>DHCP-Server</h2>${NW?.fehler ? `<p class="hold">${esc(NW.fehler)}</p>` : ''}<p class="m">${!NW ? 'Wird geladen …' : !NW.moeglich ? 'Den DHCP-Server gibt es nur, wenn Zeronado auf Linux läuft.' : NW.aktiv?.length ? 'Verteilt Adressen an ' + esc(und(NW.aktiv)) + '.' : 'Ausgeschaltet, dein Router verteilt die Adressen. Einschalten kannst du ihn bei jedem Netz.'}</p>${NW?.moeglich ? '<button class="btn" data-m="dsuche" style="margin-top:10px">Nach anderen DHCP-Servern suchen</button>' : ''}${v.length ? `<h3 style="margin:18px 0 4px">Vergebene Adressen</h3>${v.map(x => ez(esc(x.name || x.mac), `<span class="num">${esc(x.ip)}, ${esc(x.mac)}</span>`, `<span class="m s">bis ${uhr(new Date(x.bis))} Uhr</span>`)).join('')}` : ''}</div>
<div class="ein" style="padding-top:0"><h2>IPv6</h2>${ipv6Teil()}</div>
<div class="ein" style="padding-top:0"><h2>Eigene Namen</h2><p class="m">Damit erreichst du Geräte zu Hause unter einem Namen, zum Beispiel nas.home. Mit *. am Anfang gilt er auch für alles davor.</p>${eingabe('dns.heimname', 'Benannte Geräte von selbst', d.heimname ? `„Büro Drucker“ ist zum Beispiel unter buero-drucker.${esc(d.heimname)} erreichbar. Leer lassen zum Ausschalten.` : 'Trage eine Endung ein, zum Beispiel home. Dann ist „Büro Drucker“ unter buero-drucker.home erreichbar.', 'home')}${d.namen.map((n, i) => ez(esc(n.name), 'führt zu ' + esc(n.ziel), `<button class="btn rot" data-m="ename" data-w="${i}">Entfernen</button>`)).join('')}<div class="zweier"><label class="lab">Name<input class="feld" id="enn" placeholder="nas.home" autocomplete="off" spellcheck="false"></label><label class="lab">Adresse oder Domain<input class="feld" id="enz" placeholder="192.168.1.10" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="ename" data-w="">Hinzufügen</button></div></div>
<div class="ein" style="padding-top:0"><h2>Bestimmte Domains woanders fragen</h2><p class="m">Zum Beispiel fritz.box beim Router oder die Firmen-Domain beim Server der Firma.</p>${d.weiterleiten.map((n, i) => ez(esc(n.domain), 'fragt ' + esc(n.adresse), `<button class="btn rot" data-m="weiter" data-w="${i}">Entfernen</button>`)).join('')}<div class="zweier"><label class="lab">Domain<input class="feld" id="wed" placeholder="fritz.box" autocomplete="off" spellcheck="false"></label><label class="lab">IP-Adresse des DNS-Servers<input class="feld" id="wea" placeholder="192.168.1.1" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="weiter" data-w="">Hinzufügen</button></div></div>
<div class="ein" style="padding-top:0">${auf('nerl', `Wer diesen Server benutzen darf, ${zahlw(d.erlaubte_netze.length, 'Netz', 'Netze')}`, `<p class="m">Voreingestellt sind alle privaten Netze. Andere werden abgewiesen.</p><div class="ch" style="margin:10px 0">${d.erlaubte_netze.map((n, i) => `<button data-m="erl" data-w="${i}" data-sicher="Entfernen?" aria-label="${esc(n)} entfernen">${esc(n)}${I('x')}</button>`).join('')}</div><div class="zweier ein1"><label class="lab">Weiteres Netz<input class="feld" id="ern" placeholder="10.8.0.0/24" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="erl" data-w="">Hinzufügen</button></div>`)}</div>`;
  },

  server() {
    const s = S0.server;
    return `<div class="titel"><h1>Server</h1></div>${neuBanner()}<div id="halive">${haLive()}</div>${dtTeil(['server', 'gemeinsam'], 'Beantworten sie DNS-Anfragen?', 'Fragt jeden Server und die gemeinsame Adresse von hier aus ab.')}<div id="haein">${haEin()}</div>
<div class="ein" style="padding-top:0"><h2>Dieser Server</h2>${[['DNS', s.dns.join(', ')], ['Oberfläche', s.web], ['Arbeitsspeicher', z(s.speicher_mb) + ' MB'], ...(s.cpu >= 0 ? [['Prozessor', s.cpu.toLocaleString(LOC, { maximumFractionDigits: 1 }) + ' % ausgelastet']] : []), ...(s.platz ? [['Freier Speicherplatz', (s.platz_frei / 2 ** 30).toLocaleString(LOC, { maximumFractionDigits: 1 }) + ' von ' + (s.platz / 2 ** 30).toLocaleString(LOC, { maximumFractionDigits: 1 }) + ' GB']] : []), ['Läuft seit', wann1(new Date(s.seit))], ['System', s.system]].map(p => `<div class="pr"><span>${p[0]}</span><span class="num" style="overflow-wrap:anywhere">${esc(p[1])}</span></div>`).join('')}${HA?.gekoppelt ? '<div style="height:12px"></div>' : '<p class="m" style="margin:10px 0 12px">Trage in deinem Router die IP-Adresse dieses Servers als DNS-Server ein. Dann fragen alle Geräte automatisch hier nach.</p>'}${S0.neustart_moeglich ? '<button class="btn" data-m="neustart" data-sicher="Jetzt neu starten?">Server neu starten</button>' : ''}</div>${upTeil()}`;
  },

  einst() {
    const l = E0().protokoll, d = E0().dns, k = S0.ki_einstellung;
    const T = {
      allg: () => `${anzeigeTeil()}<h2 class="zw">Einrichtung</h2>${ez('Einrichtung noch einmal durchgehen', 'Führt dich durch Schutz, Auflösung, Netz und KI. Bisheriges bleibt vorausgewählt.', '<button class="btn" data-m="ass">Starten</button>')}`,
      block: () => `<h2>Betrug und Heimnetz</h2>${betrugTeil()}<h2 class="zw">Blockierte Domains</h2>${auswahl('dns.sperr_ttl', 'So lange merken sich Geräte eine Blockierung', 'Kurz heißt: Freigaben wirken schneller.', mitListe([[10, '10 Sekunden'], [60, '1 Minute'], [300, '5 Minuten'], [3600, '1 Stunde']], d.sperr_ttl, v => v + ' Sekunden'))}${auswahl('listen_stunde', 'Listen neu laden', 'Einmal am Tag, am besten nachts.', [...Array(24)].map((_, i) => [i, i + ' Uhr']))}${listenDNS()}${auf('erwblock', 'Erweitert', `${auswahl('dns.blockantwort', 'Antwort auf blockierte Domains', 'Bei Geräten, die danach sehr oft erneut fragen, hilft manchmal „Gibt es nicht“.', [['null', 'Leere Adresse (0.0.0.0)'], ['nxdomain', 'Gibt es nicht (NXDOMAIN)'], ['refused', 'Abgelehnt (REFUSED)']])}${schalter('dns.ohne_ipv6', 'IPv6-Adressen weglassen', 'Hilft, wenn dein Anschluss kein IPv6 hat und Seiten deshalb langsam laden.')}${auswahl('dns.anfragen_je_minute', 'Höchstens so viele Anfragen je Gerät', 'Bremst Geräte, die außer Kontrolle geraten.', mitListe([[0, 'Ohne Grenze'], [300, '300 in der Minute'], [1000, '1.000 in der Minute'], [3000, '3.000 in der Minute']], d.anfragen_je_minute, v => z(v) + ' in der Minute'))}`)}`,
      jugend: () => `<p class="m" style="margin-bottom:14px">Google, Bing, DuckDuckGo und Brave zeigen dann nur jugendfreie Treffer, auch wenn jemand den Filter dort ausschaltet.</p><div class="ab"><h3>Für wen</h3>${werWahl(d.safesearch, 'ss')}</div>${auswahl('dns.youtube', 'YouTube zusätzlich einschränken', 'Blendet für dieselben Geräte nicht jugendfreie Videos aus, streng auch die Kommentare.', [['aus', 'Nicht einschränken'], ['mittel', 'Mittel'], ['streng', 'Streng']])}${ez('Dienste sperren', 'TikTok, Spiele oder Streaming für einzelne Geräte oder Gruppen, auch nur zu bestimmten Zeiten.', '<button class="btn" data-s="dienste">Dienste öffnen</button>')}`,
      log: () => `${auswahl('protokoll.umfang', 'Was festgehalten wird', 'Die Zahlen auf der Übersicht bleiben davon unberührt.', [['voll', 'Domain und Gerät'], ['ohne-geraet', 'Nur Domain, ohne Gerät'], ['aus', 'Nichts']])}${schalter('protokoll.speichern', 'Auf der Festplatte speichern', 'Sonst ist das Protokoll nach einem Neustart leer.')}${auswahl('protokoll.tage', 'Aufbewahren', 'Ältere Tage werden von selbst gelöscht.', mitListe([[1, '1 Tag'], [7, '7 Tage'], [30, '30 Tage'], [90, '90 Tage'], [365, '1 Jahr']], l.tage, v => v + ' Tage'))}${eingabe('protokoll.syslog', 'An einen Syslog-Server schicken', 'Leer lassen, wenn du keinen hast. Es geht unverschlüsselt durchs Netz.', 'udp://192.168.1.5:514')}<div class="ab" style="margin-top:18px"><h3>Diese Geräte nie aufzeichnen</h3><div class="ch">${D.filter(x => !x.neu && !SELBST(x)).map(x => `<button data-lo="${esc(x.id)}" aria-pressed="${l.ohne.includes(x.id)}">${FI(x.sy, gfarbe(x))}${esc(x.name)}</button>`).join('') || '<span class="m">Benenne zuerst unter „Geräte“ ein Gerät.</span>'}</div></div><div class="zeile" style="max-width:460px">${S0.protokoll_tage.length ? '<a class="btn" href="api/protokoll/export" download>Als Tabelle laden</a><a class="btn" href="api/protokoll/export?form=json" download>Als JSON laden</a>' : ''}<button class="btn rot" data-m="logweg" data-sicher="Alles endgültig löschen?">Protokoll löschen</button></div>`,
      geraete: () => `${schalter('erkennung.an', 'Geräteart erkennen', 'Schätzt Handy, Tablet, Fernseher und anderes aus Hersteller, Gerätename und typischen Domains. Du kannst es bei jedem Gerät ändern.')}${eingabe('erkennung.namensserver', 'Gerätenamen vom Router holen', 'IP-Adresse deines Routers. Leer lassen, wenn dieser Server die Adressen verteilt.', '192.168.1.1')}${ez('Automatisch in Gruppen einsortieren', 'Nach Netz oder Geräteart, festgelegt bei der Gruppe.', '<button class="btn" data-s="gruppen">Gruppen öffnen</button>')}`,
      ki: kiEinst,
      zugang: () => { const url = location.origin; return `<p class="m">Mit einem Schlüssel dürfen eigene Skripte, Home Assistant oder eine KI wie Claude auf diesen Server zugreifen. Konten, Schlüssel und Server verwalten sie damit nie.</p>${S0.schluessel.map(k => ez(esc(k.name), `${k.nur_lesen ? 'Darf nur lesen' : 'Darf lesen und ändern'}, ${zeitp(k.zuletzt) ? 'zuletzt benutzt ' + wann1(zeitp(k.zuletzt)) : 'noch nie benutzt'}`, `<button class="btn rot" data-m="keyweg" data-w="${esc(k.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>`)).join('')}
<div class="zweier"><label class="lab">Wofür<input class="feld" id="keyn" placeholder="Claude auf dem Laptop" maxlength="60" autocomplete="off"></label><label class="lab">Rechte<select class="feld" id="keyr">${optl([['1', 'Nur lesen'], ['', 'Lesen und ändern']], '1')}</select></label><button class="btn" data-m="keyneu">Schlüssel erzeugen</button></div>
${neuKey ? `<div class="satz2" style="margin-top:14px"><b>Kopiere den Schlüssel jetzt, er wird nur einmal gezeigt.</b>${kopBox(neuKey, 'Zugangsschlüssel')}<p class="s">So bindest du ihn in Claude Code ein:</p>${kopBox(`claude mcp add --transport http zeronado ${url}/mcp --header "Authorization: Bearer ${neuKey}"`, 'Befehl')}</div>` : ''}
<details><summary>So greifst du zu</summary><div class="pr"><span>MCP-Adresse</span><span class="num">${esc(url)}/mcp</span></div><div class="pr"><span>API-Adresse</span><span class="num">${esc(url)}/api/</span></div><div class="pr"><span>Anmeldung</span><span class="num">Authorization: Bearer &lt;Schlüssel&gt;</span></div><table class="api"><tbody>${[['GET stand', 'Alles auf einen Blick: Geräte, Gruppen, Regeln, Listen'], ['GET statistik?tage=7', 'Zahlen je Gerät für 1, 7 oder 30 Tage'], ['GET protokoll?n=50&suche=', 'Letzte Anfragen, mit tag=JJJJ-MM-TT ein früherer Tag'], ['GET pruefen?geraet=&domain=', 'Ob ein Gerät eine Domain erreicht und warum'], ['POST pause', '{"minuten": 5} schaltet den Schutz so lange aus, 0 wieder ein'], ['POST frei', '{"domain": "…", "minuten": 10} gibt eine Domain frei'], ['PUT regeln', 'Regel anlegen oder ändern'], ['POST geraete/{id}/schutz', '{"gesperrt": true} sperrt einem Gerät das Internet'], ['PUT einstellungen', 'Einstellungen ändern']].map(x => `<tr><td><code>${esc(x[0])}</code></td><td>${esc(x[1])}</td></tr>`).join('')}</tbody></table></details>`; },
      verlauf: verlaufTeil,
      weg: unterwegsTeil, filter: filterTeil,
    sich: () => `${ez('Einstellungen sichern', 'Listen, Regeln, Geräte, Gruppen und Netze. Passwörter und Schlüssel sind nicht enthalten.', '<a class="btn" href="api/sicherung" download>Herunterladen</a>')}${einspielTeil()}${autoTeil()}${impTeil()}`
    };
    return `<div class="titel"><h1>Einstellungen</h1><div class="seg reiter">${[['allg', 'Allgemein'], ['block', 'Schutz'], ['jugend', 'Jugendschutz'], ['log', 'Protokoll'], ['geraete', 'Geräte'], ['ki', 'KI'], ['zugang', 'Zugang'], ['weg', 'Unterwegs'], ['filter', 'Webfilter'], ['sich', 'Sicherung'], ['verlauf', 'Verlauf']].map(x => `<button data-m="etab" data-w="${x[0]}" class="${einT == x[0] ? 'on' : ''}" aria-pressed="${einT == x[0]}">${x[1]}</button>`).join('')}</div></div>${neuBanner()}<div class="ein" style="padding-top:6px">${T[einT]()}</div>`;
  },

  ki: () => kiSeite()
});

// Findet man mit der großen Suche einen Dienst oder eine Kategorie, führt das zum Sperren.
function suchTreffer() {
  const q = such.trim().toLowerCase(); if (!darfRegeln() || q.length < 2) return '';
  const l = [...(S0.kategorien || []).filter(k => katPasst(k, q)).map(k => [k, FI(KATS[k] || 'globe', kf(k)), 'Kategorie ']), ...S0.dienste.filter(d => d.name.toLowerCase().includes(q)).slice(0, 6).map(d => [d.name, dienstBild(d), ''])];
  return l.length ? `<div class="tref"><span class="m s">Erlauben oder blockieren:</span><div class="ch">${l.map(x => `<button data-m="suchd" data-w="${esc(x[0])}">${x[1]}${x[2]}${esc(x[0])}</button>`).join('')}</div></div>` : '';
}

const SCHNELL = ['Schneller erster Aufruf', 'Fragt bei neuen Namen gleichzeitig selbst und beim Anbieter, die schnellere Antwort zählt. Der Anbieter sieht dann jeden neu aufgerufenen Namen.', 'Der Anbieter wird bei neuen Namen gleichzeitig gefragt und sieht sie deshalb alle.'];
const MODT = [['Selbst auflösen', 'Fragt die zuständigen Server im Internet direkt. Kein DNS-Anbieter sieht alle deine Anfragen.'], ['Über einen Anbieter', 'Leitet alles an einen entfernten DNS-Server deiner Wahl weiter, üblicherweise verschlüsselt.'], ['Selbst auflösen, Anbieter als Reserve', 'Empfohlen. Der Anbieter sieht nur die Anfragen, bei denen das eigene Auflösen scheitert.']];
function reserve() {
  const a = S0.aufloesung; if (a.modus == 'selbst') return '';
  const an = a.anbieter.filter(x => x.an), r = a.modus == 'selbst+reserve', n = Object.values(heute.geraete).reduce((s, g) => s + g.a.reduce((t, x) => t + x.w[3], 0), 0), zl = zeitp(S0.reserve_zuletzt), st = S0.gestoert;
  return `<div class="ein" style="padding-bottom:0"><h2>${r ? 'Reserve' : 'Anbieter'}</h2>
${r ? `<div class="ez" style="border:0"><div><b><i class="p ${st ? an.length ? 'w' : 'b' : an.length ? '' : 'w'}"></i> &nbsp;${st ? an.length ? 'Die Reserve springt gerade ein' : 'Neue Domains werden nicht gefunden' : an.length ? 'Löst selbst auf, Reserve steht bereit' : 'Löst selbst auf, ohne Reserve'}</b><div class="m s">${!an.length ? 'Es ist kein Anbieter eingeschaltet. Schalte unten mindestens einen ein.' : st ? 'Das eigene Auflösen scheitert. Es wird weiter versucht und übernimmt wieder, sobald es klappt.' : n ? `Heute ${z(n)} Anfragen über die Reserve${zl ? ', zuletzt ' + wann1(zl) : ''}.` : 'Heute wurde sie noch nicht gebraucht.'}</div></div></div>` : ''}
${r && an.some(x => !x.unverschluesselt) ? ez(SCHNELL[0], SCHNELL[1], sw(a.schnell, 'aschnell', '', SCHNELL[0])) : ''}${atTeil(a, an)}${a.anbieter.map((x, i) => ez(esc(x.name), `${protName(x)}, ${esc(x.adresse)}${atText(x)}, ${x.an ? an.indexOf(x) == 0 ? 'wird zuerst gefragt' : 'folgt, wenn ' + esc(an[0].name) + ' nicht antwortet' : 'ausgeschaltet'}`, `<div class="kn">${protWahl(x, i)}${i && !(a.nach_tempo && an.length > 1) ? `<button class="btn" data-vor="${i}">Zuerst fragen</button>` : ''}<button class="btn rot" data-aweg="${i}" data-sicher="Wirklich entfernen?">Entfernen</button><button class="sw" role="switch" aria-checked="${x.an}" aria-label="${esc(x.name)}" data-anb="${i}"></button></div>`)).join('')}
${auf('anbneu', 'Weiteren DNS-Server hinzufügen', `${S0.anbieter_katalog.map((x, i) => a.anbieter.some(y => ipA(y.adresse) == ipA(x.adresse)) ? '' : ez(esc(x.name), esc(x.text), `<button class="btn" data-m="akat" data-w="${i}">Hinzufügen</button>`)).join('')}
<div class="dreier vierer"><label class="lab">Eigener DNS-Server<input class="feld" id="aname" placeholder="Name" maxlength="60"></label><label class="lab">IP-Adresse<input class="feld" id="aip" placeholder="192.168.1.1" autocomplete="off" spellcheck="false"></label><label class="lab">Verschlüsselung<select class="feld" id="aprot">${optl([['-', 'Keine'], ...Object.entries(PROT).map(([k, p]) => [k, p[0]])], '-')}</select></label><label class="lab">Name im Zertifikat<input class="feld" id="atls" placeholder="dns.beispiel.de" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="aeigen">Hinzufügen</button></div>`)}
${r ? ez('Wann die Reserve einspringt', 'Wenn bis dahin keine Antwort da ist oder die zuständigen Server einen Fehler melden. Blockierte Domains und gefälschte Antworten gehen nie an die Reserve.', `<select class="feld kurz" id="awart" aria-label="Wartezeit">${optl(mitListe([[1000, 'Nach 1 Sekunde'], [2000, 'Nach 2 Sekunden'], [4000, 'Nach 4 Sekunden']], a.wartezeit_ms, v => `Nach ${z(v / 1000)} Sekunden`), a.wartezeit_ms)}</select>`, 'style="margin-top:14px"') : ''}</div>`;
}

async function kopiere(t) {
  try { await navigator.clipboard.writeText(t); } catch { // ohne https gibt es die Zwischenablage nicht
    const a = document.createElement('textarea'); a.value = t; document.body.append(a); a.select(); document.execCommand('copy'); a.remove();
  }
  sag('Kopiert');
}
const listeE = (p, w, neu, text) => { const l = [...holeE(p)]; if (w === '') l.push(neu); else l.splice(+w, 1); const alt = holeE(p); return tu(() => api('PUT', 'einstellungen', teilE(p, l)), w === '' ? text : 'Entfernt', () => api('PUT', 'einstellungen', teilE(p, alt))); }; // bei Fehlern bleibt das Eingetippte stehen

const MK = {
  ...KM, ...DM, ...FM, ...BM, ...XM, ...SM, ...ZM, ...PM, ...RM,
  kop: kopiere,
  suchd: w => { geh('dienste'); such = w; $('#such').value = w; alles(); },
  ean: p => setzeE(p, !holeE(p)),
  etab: w => { einT = w; wahl = null; $('#seite').classList.remove('auf'); if (seite == 'einst') alles(); else geh('einst'); $('#haupt').scrollTop = 0; if (w == 'verlauf') ladeVerlauf(); },
  laden: () => tu(() => api('POST', 'listen/laden'), 'Die Listen werden jetzt neu geladen'),
  // Gruppen und Dienste
  gneu: w => { gName = w; waehle('neu'); $('#gname').focus(); },
  gauf: w => { gName = ''; waehle(w); },
  gsp: w => inForm(() => api('PUT', 'gruppen', { id: w, name: $('#gname').value, geraete: viele('gd'), netze: viele('gn'), arten: viele('ga') }), 'Gruppe gespeichert'),
  gweg: w => inForm(() => api('DELETE', 'gruppen/' + w), 'Gruppe entfernt'),
  gz: w => { const d = ger(wahl); tu(async () => { wahl = (await api('PUT', 'geraete/' + enc(d.id), { name: d.name, symbol: d.symbol, gruppe: w, ips: d.ips, mac: d.mac || '' })).id; }, `${d.name}: ${w == '-' ? 'keine Gruppe' : w ? 'Gruppe ' + G[w] : 'Gruppe wird automatisch gewählt'}`); },
  dfuer: w => { dz = w; geh('dienste'); },
  katd: w => { kOffen.add('dk:' + w); geh('dienste'); const k = document.getElementById(rId('dk:' + w)); k?.scrollIntoView(); k?.querySelector('button').focus({ preventScroll: true }); },
  di: w => { const k = S0.dienste.find(d => d.name == w).kategorie, b = !wirkt(dz, k, w).b, ziel = dz; tu(() => schalteDienst(ziel, k, w, b), `${w} ist für ${wname(ziel)} ${b ? 'blockiert' : 'erlaubt'}`, () => schalteDienst(ziel, k, w, !b)); },
  dzeit: w => neueRegel({ kat: [w], wer: [dz], von: '20:00', bis: '06:00' }),
  dk: w => { const b = !wirkt(dz, w).b, ziel = dz; tu(() => schalteDienst(ziel, w, '', b), `${w} ist für ${wname(ziel)} ${b ? 'blockiert' : 'erlaubt'}`); },
  // Auflösung und Netzwerk
  nneu: w => { waehle(w); $('#nname').focus(); },
  ndh: (w, b) => { const an = b.getAttribute('aria-checked') != 'true', v = netz4($('#nber').value.trim()); b.setAttribute('aria-checked', an); $('#ndhf').hidden = !an; if (v) { $('#nvon').value ||= v.von; $('#nbis').value ||= v.bis; } },
  async nsp(w, b) {
    const alt = S0.netze.find(n => n.id == w), an = $('[data-m="ndh"]').getAttribute('aria-checked') == 'true';
    if (an && !alt?.dhcp?.an) sag('Sucht zuerst nach anderen DHCP-Servern …');
    const x = { id: w, name: $('#nname').value, bereich: $('#nber').value.trim(), vlan: +$('#nvlan').value || 0, gruppe: $('#ngr').value, trotzdem: !!b.dataset.trotz };
    if (an || alt?.dhcp) x.dhcp = { an, von: $('#nvon').value.trim(), bis: $('#nbis').value.trim(), gateway: $('#ngw').value.trim(), stunden: +$('#nstd').value || 24 };
    await inForm(async () => { if (an && !x.dhcp.gateway) throw new Error('Gib die Adresse des Routers an, sonst kommen die Geräte nicht ins Internet.'); await api('PUT', 'netze', x); }, 'Netz gespeichert');
    $('[data-trotz]')?.remove();
    if (fehler.startsWith('Es verteilt schon')) $('#seite .fehl').insertAdjacentHTML('afterend', `<button class="btn" data-m="nsp" data-w="${esc(w)}" data-trotz="1" style="margin-bottom:12px">Trotzdem einschalten</button>`);
    if (!form) ladeNetz();
  },
  nweg: w => inForm(() => api('DELETE', 'netze/' + w), 'Netz entfernt'),
  async dsuche(w, b) { b.disabled = true; b.textContent = 'Sucht …'; try { const f = (await api('POST', 'netzwerk/suche')).funde || []; sag(f.length ? 'Gefunden: ' + und(f.map(x => x.server + ' an ' + x.schnittstelle)) : 'Kein anderer DHCP-Server hat geantwortet.'); } catch (e) { schlecht(e.message); } alles(); },
  ename: w => listeE('dns.namen', w, w === '' && { name: $('#enn').value.trim(), ziel: $('#enz').value.trim() }, 'Name hinzugefügt'),
  weiter: w => listeE('dns.weiterleiten', w, w === '' && { domain: $('#wed').value.trim(), adresse: mitPort($('#wea').value, 53) }, 'Weiterleitung hinzugefügt'),
  erl: w => listeE('dns.erlaubte_netze', w, w === '' && $('#ern').value.trim(), 'Netz erlaubt'),
  // Server
  async neustart() {
    const alt = S0.server.seit; if (!await tu(() => api('POST', 'neustart'))) return;
    sag('Startet neu …'); liveAn = false;
    for (let i = 0; i < 40; i++) { await new Promise(r => setTimeout(r, 1500)); try { await lade(); if (S0.server.seit != alt) { liveAn = true; alles(); sag('Der Server läuft wieder'); return; } } catch { /* noch nicht wieder da */ } }
    liveAn = true; sag('Der Server meldet sich nicht zurück. Sieh auf dem Gerät nach.');
  },
  trennen: () => tu(async () => { await api('DELETE', 'verbund/haupt'); await haHolen(); }, 'Vom Hauptserver getrennt. Alle Einstellungen bleiben hier erhalten.'),
  nebenweg: w => tu(async () => { await api('DELETE', 'verbund/neben/' + w); neuCode = ''; await haHolen(); }, 'Entfernt'),
  keyneu: () => { const x = { name: $('#keyn').value, nur_lesen: !!$('#keyr').value }; tu(async () => { neuKey = (await api('PUT', 'schluessel', x)).schluessel; }, 'Schlüssel erzeugt'); },
  keyweg: w => tu(async () => { await api('DELETE', 'schluessel/' + w); neuKey = ''; }, 'Schlüssel entfernt'),
  logweg: () => tu(async () => { await api('DELETE', 'protokoll'); L = []; LV = []; }, 'Protokoll gelöscht'),

  ass: () => assistent(),
  // KI
  kiaus: () => tu(() => api('PUT', 'ki', { ...S0.ki_einstellung, an: false }), 'KI ausgeschaltet'),
  kif: w => tu(() => api('PUT', 'ki', { ...S0.ki_einstellung, [w]: !S0.ki_einstellung[w] }), 'Gespeichert'),
  async erkl(w, b) { b.disabled = true; b.textContent = 'Denkt nach …'; try { kiT[w] = (await api('POST', 'ki/erklaeren', { domain: w, geraet: ger(wahl)?.id || L.find(l => l.nr == wahl)?.geraet || '' })).antwort; } catch (e) { schlecht(e.message); } rand(); },
  kiregel: w => { const [i, j] = w.split(':'), r = kiV[i].r[j]; tu(async () => { const { ok, ...x } = r; await api('PUT', 'regeln', x); r.ok = true; }, 'Regel übernommen, gilt ab sofort'); },
  // Ersteinrichtung
  azur: () => { asLies(); AS.n--; AS.f = ''; asZeig(); },
  aweiter: () => asWeiter(),
  aart: w => { asLies(); if (AS.pr && w == 'neu') { api('DELETE', 'verbund/pruefung/' + enc(AS.pr.id)).catch(() => { }); AS.pr = null; } AS.art = w; asZeig(); },
  aueber: async () => { try { await api('PUT', 'eingerichtet', { fertig: true }); await lade(); zeigApp(); } catch (e) { AS.f = e.message; asZeig(); } },
  astufe: w => { AS.listen = new Set(STUFEN[w][2]); AS.stufe = w; asZeig(); },
  aliste: w => { AS.listen.has(w) ? AS.listen.delete(w) : AS.listen.add(w); AS.stufe = ''; asZeig(); },
  amodus: w => { asLies(); AS.modus = w; asZeig(); },
  aanb: w => { AS.anb.has(w) ? AS.anb.delete(w) : AS.anb.add(w); asLies(); asZeig(); },
  anetz: w => { asLies(); const n = AS.netze[+w]; n.an = !n.an; asZeig(); },
  avlan: () => { asLies(); AS.netze.push({ name: '', bereich: '', vlan: '', gruppe: '', an: true, neu: true }); asZeig(); },
  adhcp: w => { asLies(); AS.dhcp = w == '1'; asZeig(); },
  asw: w => { asLies(); AS[w] = !AS[w]; asZeig(); },
  aki: w => { asLies(); AS.kart = w; asZeig(); }
};

// Eingaben
function mehrEingabe(t) {
  if (t.id == 'edsuche') { edS = t.value; $('#edl').innerHTML = dienstChips(entw); return true; }
  return !!t.dataset.e || t.id == 'dziel' || t.id == 'logtag';
}
document.addEventListener('change', async e => {
  const t = e.target; if (!S0) return;
  if ('tempo' in t.dataset) { tempo = +t.value; merk.setze('tempo', tempo); takt(); }
  else if (t.id == 'dziel') { dz = t.value; alles(); }
  else if (t.id == 'awart') { const [f, r] = aufl(a => a.wartezeit_ms = +t.value); tu(f, 'Gespeichert', r); }
  else if (t.id == 'kart') { if (AS && $('#app').hidden) { asLies(); AS.kart = t.value; asZeig(); } else { AS = { kart: t.value }; rand(); AS = null; } }
  else if (t.id == 'sichf') { if (!t.files[0]) return; sichD = { name: t.files[0].name, datei: t.files[0] }; sichK = false; alles(); }
  else if (t.dataset.e) { const p = t.dataset.e, alt = holeE(p), w = p == 'erkennung.namensserver' ? mitPort(t.value, 53) : t.value.trim(); setzeE(p, typeof alt == 'number' ? +w : w, undefined, t); }
});
document.addEventListener('click', e => {
  const b = e.target.closest('[data-ss],[data-lo]'); if (!b || !S0) return;
  if (b.dataset.ss) { const l = E0().dns.safesearch, w = b.dataset.ss; setzeE('dns.safesearch', w == 'alle' && l.includes(w) ? [] : umW(l, w)); }
  else { const l = E0().protokoll.ohne, w = b.dataset.lo; setzeE('protokoll.ohne', l.includes(w) ? l.filter(x => x != w) : [...l, w]); }
});

// Ersteinrichtung in Schritten. Jeder Schritt speichert, sobald man weitergeht.
const STUFEN = {
  locker: ['Zurückhaltend', 'Blockiert das Nötigste. Alles funktioniert wie gewohnt.', ['light', 'schadmittel', 'fake']],
  normal: ['Ausgewogen', 'Empfohlen. Werbung, Tracker, Betrugsseiten und Gerätetelemetrie.', ['werbung', 'schad', 'fake', 'telemetrie']],
  streng: ['Streng', 'Blockiert viel mehr. Ab und zu musst du eine Seite freigeben.', ['proplus', 'schad', 'fake', 'telemetrie', 'fernseher', 'windows', 'popup']]
};
const ASL = ['Willkommen', 'Schutz', 'Auflösung', 'Netz', 'Geräte', 'KI', 'Fertig'];
async function assistent() {
  const a = S0.aufloesung, kinder = S0.gruppen.find(g => g.id == 'kinder');
  AS = { n: 0, f: '', art: 'neu', listen: new Set(S0.listen.filter(l => l.an).map(l => l.id)), stufe: '', modus: a.modus, schnell: !!a.schnell, anb: new Set(a.anbieter.filter(x => x.an).map(x => ipA(x.adresse))), eigen: '', netze: [], dhcp: S0.netze.some(n => n.dhcp?.an), erk: E0().erkennung.an, ns: E0().erkennung.namensserver, log: E0().protokoll.umfang != 'voll' ? E0().protokoll.umfang : E0().protokoll.speichern ? String(E0().protokoll.tage) : 'kurz', jug: !!kinder && E0().dns.safesearch.includes('g:kinder'), kart: S0.ki ? kiArt(S0.ki_einstellung) : '', kd: {} };
  if (!S0.eingerichtet && [...AS.listen].sort().join() == 'schad,telemetrie,werbung') AS.listen = new Set(STUFEN.normal[2]); // unveränderte Vorgabe
  $('#app').hidden = true; $('#tor').hidden = false; asZeig();
  try { NW = await api('GET', 'netzwerk'); } catch { NW = { schnittstellen: [] }; }
  const g = gefunden();
  AS.netze = [...S0.netze.map(n => ({ ...n, an: true })), ...g.filter(n => !S0.netze.some(x => x.bereich == n.bereich)).map((n, i) => ({ name: i || S0.netze.length ? n.s : 'Heimnetz', bereich: n.bereich, vlan: '', gruppe: '', an: true, neu: true }))];
  if (AS.n == 3) asZeig();
}
const asWahl = (m, w, an, t, x) => `<button role="radio" aria-checked="${an}" class="${an ? 'on' : ''}" data-m="${m}" data-w="${w}"><span class="ra"></span><span><b>${t}</b><br><span class="m">${x}</span></span></button>`;
const asSch = (w, t, x) => ez(t, x, sw(AS[w], 'asw', w, t));
const AST = [
  () => `<h1>Willkommen</h1><p class="m">In wenigen Schritten ist Zeronado eingerichtet. Alles lässt sich später in der Oberfläche ändern.</p><div class="wahl" role="radiogroup" aria-label="Art der Einrichtung">${asWahl('aart', 'neu', AS.art == 'neu', 'Neu einrichten', 'Dieser Server ist der erste oder einzige in deinem Netz.')}${asWahl('aart', 'zweit', AS.art == 'zweit', 'Als weiteren Server anschließen', 'Übernimmt alles von einem Server, der schon läuft.')}</div>${AS.pr ? `<h3>Zahl vergleichen</h3><p>Geh zurück zum ersten Server. Dort muss dieselbe Zahl stehen wie hier:</p><div class="hfin num">${esc(AS.pr.fingerabdruck)}</div>${AS.pr.bestaetigt ? '<p class="hold">Bestätige sie dort. Hier geht es danach von selbst weiter.</p>' : `<label class="lab">Tippe die Zahl vom Hauptserver ein<input class="feld" id="afin" value="${esc(AS.finger || '')}" inputmode="numeric" autocomplete="off" spellcheck="false"></label><p class="m s">Steht dort eine andere Zahl, sitzt jemand dazwischen. Dann wähle „Neu einrichten“ und erzeuge am Hauptserver einen neuen Code.</p>`}` : AS.art == 'zweit' ? '<label class="lab" style="margin-top:18px">Kopplungscode, du erzeugst ihn am ersten Server auf der Seite „Server“<input class="feld" id="avein" autocomplete="off" spellcheck="false"></label>' : ''}`,
  () => {
    const da = S0.listen.filter(l => !S0.katalog.some(k => k.id == l.id)), chip = l => `<button data-m="aliste" data-w="${esc(l.id)}" aria-pressed="${AS.listen.has(l.id)}" title="${esc(l.text)}">${esc(l.name)}</button>`;
    const n = [...new Set(S0.katalog.map(k => k.zweck))];
    return `<h1>Wie viel soll blockiert werden?</h1><div class="wahl" role="radiogroup" aria-label="Schutzstufe">${Object.entries(STUFEN).map(([k, s]) => asWahl('astufe', k, AS.stufe == k || !AS.stufe && AS.listen.size == s[2].length && s[2].every(x => AS.listen.has(x)), s[0], s[1])).join('')}</div><p class="m" style="margin:18px 0 0">Ausgewählt: ${esc(und([...S0.katalog, ...da].filter(l => AS.listen.has(l.id)).map(l => l.name))) || 'noch keine Liste'}</p><details data-kauf="asl" ${kOffen.has('asl') ? 'open' : ''}><summary>Listen einzeln auswählen</summary><p class="m s">${AS.listen.size} von höchstens 32 ausgewählt</p>${n.map(zw => `<h4>${esc(zw)}</h4><div class="ch">${S0.katalog.filter(k => k.zweck == zw).map(chip).join('')}</div>`).join('')}${da.length ? `<h4>Eigene</h4><div class="ch">${da.map(chip).join('')}</div>` : ''}</details>`;
  },
  () => `<h1>Wer beantwortet die Anfragen?</h1><div class="wahl" role="radiogroup" aria-label="Auflösung">${[2, 0, 1].map(i => asWahl('amodus', MODI[i], AS.modus == MODI[i], ...MODT[i])).join('')}</div>${AS.modus == 'selbst' ? '' : `<h3>${AS.modus == 'anbieter' ? 'Anbieter' : 'Reserve'}</h3><div class="ch">${[...S0.anbieter_katalog, ...S0.aufloesung.anbieter.filter(x => !S0.anbieter_katalog.some(k => ipA(k.adresse) == ipA(x.adresse)))].map(x => `<button data-m="aanb" data-w="${esc(ipA(x.adresse))}" aria-pressed="${AS.anb.has(ipA(x.adresse))}" title="${esc(x.text || '')}">${esc(x.name)}</button>`).join('')}</div><label class="lab" style="margin-top:14px">Oder ein eigener DNS-Server, unverschlüsselt<input class="feld" id="aeig" value="${esc(AS.eigen)}" placeholder="192.168.1.1" autocomplete="off" spellcheck="false"></label>${AS.modus == 'selbst+reserve' ? asSch('schnell', SCHNELL[0], SCHNELL[1]) : ''}`}`,
  () => `<h1>Dein Netz</h1><p class="m">Mit benannten Netzen gelten Regeln für das ganze Gäste-WLAN oder ein VLAN. Geräte daraus landen auf Wunsch gleich in einer Gruppe.</p>${AS.netze.map((n, i) => `<div class="anz ${n.an ? '' : 'matt'}"><label class="lab">Name<input class="feld" data-an="name" data-i="${i}" value="${esc(n.name)}" placeholder="Gäste-WLAN" maxlength="60"></label><label class="lab">Bereich<input class="feld" data-an="bereich" data-i="${i}" value="${esc(n.bereich)}" placeholder="192.168.20.0/24" spellcheck="false"></label><label class="lab">VLAN<input class="feld" data-an="vlan" data-i="${i}" value="${n.vlan || ''}" inputmode="numeric" placeholder="ohne"></label><label class="lab">Gruppe<select class="feld" data-an="gruppe" data-i="${i}">${optl([['', 'Keine'], ...S0.gruppen.map(g => [g.id, g.name])], n.gruppe || '')}</select></label>${n.neu ? sw(n.an, 'anetz', i, 'Netz übernehmen') : '<span></span>'}</div>`).join('') || '<p class="m">Es wurde kein Netz gefunden.</p>'}<button class="lk" data-m="avlan">VLAN oder weiteres Netz hinzufügen</button>
<h3>Wer verteilt die IP-Adressen?</h3><div class="wahl" role="radiogroup" aria-label="DHCP">${asWahl('adhcp', '', !AS.dhcp, 'Der Router', 'Empfohlen, wenn du unsicher bist. Es bleibt alles, wie es ist.')}${NW?.moeglich ? asWahl('adhcp', '1', AS.dhcp, 'Dieser Server', 'Dann kennt er alle Gerätenamen. Schalte DHCP vorher im Router aus.') : ''}</div>${AS.dhcp ? asDhcp() : ''}`,
  () => `<h1>Geräte und Protokoll</h1>${asSch('erk', 'Geräteart erkennen', 'Schätzt, ob es ein Handy, Tablet oder Fernseher ist. Alles bleibt auf diesem Server.')}${ez('Gerätenamen vom Router holen', 'IP-Adresse deines Routers, freiwillig.', `<input class="feld kurz" id="ans" value="${esc(AS.ns)}" placeholder="192.168.1.1" aria-label="IP-Adresse des Routers" autocomplete="off">`)}${S0.gruppen.some(g => g.id == 'kinder') ? asSch('jug', 'Jugendschutz für die Gruppe Kinder', 'Suchmaschinen zeigen nur jugendfreie Treffer, YouTube wird eingeschränkt.') : ''}${ez('Anfragen protokollieren', 'Hilft herauszufinden, warum etwas nicht lädt.', `<select class="feld kurz" id="alog" aria-label="Anfragen protokollieren">${optl(mitListe([['7', '7 Tage aufbewahren'], ['30', '30 Tage aufbewahren'], ['kurz', 'Nur bis zum Neustart'], ['ohne-geraet', 'Ohne Gerätenamen'], ['aus', 'Nicht protokollieren']], AS.log, v => v + ' Tage aufbewahren'), AS.log)}</select>`)}`,
  () => `<h1>KI anbinden?</h1><p class="m">Sie erklärt dir Domains und schlägt Regeln vor, zum Beispiel „Kinder ab 20 Uhr kein TikTok“. Der Blocker funktioniert auch ohne.</p><div class="wahl" role="radiogroup" aria-label="KI">${asWahl('aki', '', !AS.kart, 'Ohne KI', 'Es geht nichts nach außen. Du kannst sie später einschalten.')}${asWahl('aki', AS.kart || S0.ki_anbieter, !!AS.kart, 'KI anbinden', 'Zum Beispiel OpenRouter, Claude, ChatGPT oder Ollama auf dem eigenen Rechner.')}</div>${AS.kart ? `<div style="margin-top:18px">${kiFelder(S0.ki_einstellung, AS.kart)}</div>` : ''}`,
  () => { const ip = gefunden().map(n => n.ip); return AS.art == 'zweit' ? '<h1>Server angeschlossen</h1><p>Hier ist nichts mehr zu tun. Dieser Server hat alle Einstellungen übernommen und gleicht sie laufend ab.</p><p class="m">Den Rest erledigst du am ersten Server auf der Seite „Server“. Dort steht auch, welche Adresse in den Router gehört.</p>' : `<h1>Fast geschafft</h1><p>Trage jetzt in deinem Router diesen Server als DNS-Server ein, dann fragen alle Geräte hier nach.</p>${ip.length ? ip.map(x => kopBox(x, 'Adresse')).join('') : kopBox(location.hostname, 'Adresse')}<ol class="schritte"><li>Öffne die Oberfläche deines Routers, bei der FRITZ!Box unter Heimnetz, Netzwerk, Netzwerkeinstellungen, IPv4-Einstellungen.</li><li>Ersetze dort den lokalen DNS-Server durch die Adresse oben.</li><li>Verbinde deine Geräte neu mit dem WLAN.</li></ol><p class="m">Ein zweiter Server als Ausfallschutz lässt sich später unter „Server“ hinzufügen.</p>`; }
];
const asDhcp = () => { const n = AS.netze.find(x => x.an && netz4(x.bereich)), v = n && netz4(n.bereich), d = n?.dhcp || {}; return n ? `<p class="m" style="margin-top:14px">Verteilt wird in ${esc(n.name || n.bereich)}. Weitere Netze stellst du später unter „Netzwerk“ ein.</p><div class="paar" style="margin-top:10px"><label class="lab">Erste Adresse<input class="feld" id="advon" value="${esc(AS.advon || d.von || v.von)}"></label><label class="lab">Letzte Adresse<input class="feld" id="adbis" value="${esc(AS.adbis || d.bis || v.bis)}"></label><label class="lab">Adresse des Routers<input class="feld" id="adgw" value="${esc(AS.adgw || d.gateway || '')}" placeholder="Zum Beispiel die, die auf .1 endet"></label></div>` : '<p class="hold" style="margin-top:14px">Dafür muss oben ein IPv4-Netz ausgewählt sein.</p>'; };
function asLies() { // Eingaben merken, bevor neu gezeichnet wird
  $$('[data-an][data-i]').forEach(x => AS.netze[+x.dataset.i][x.dataset.an] = x.value.trim());
  for (const [id, k] of [['aeig', 'eigen'], ['ans', 'ns'], ['alog', 'log'], ['advon', 'advon'], ['adbis', 'adbis'], ['adgw', 'adgw'], ['avein', 'code'], ['afin', 'finger']]) if ($('#' + id)) AS[k] = $('#' + id).value.trim();
}
function asZeig() {
  const t = $('#tor'), n = AS.n, o = t.scrollTop;
  t.innerHTML = `<div class="ass"><div class="asl"><div class="marke">${$('#kopf .marke').innerHTML}</div><ol>${ASL.map((x, i) => `<li class="${i == n ? 'on' : i < n ? 'da' : ''}" ${i == n ? 'aria-current="step"' : ''}>${x}</li>`).join('')}</ol></div><div class="asr"><div class="asi">${AST[n]()}</div><p class="fehl" role="alert" ${AS.f ? '' : 'hidden'}>${esc(AS.f)}</p><div class="asf">${n && n < 6 ? '<button class="btn" data-m="azur">Zurück</button>' : ''}<button class="btn h" data-m="aweiter" ${n == 0 && AS.pr?.bestaetigt ? 'disabled' : ''}>${n == 0 && AS.pr?.bestaetigt ? 'Wartet auf den ersten Server …' : n == 6 ? 'Zur Übersicht' : n == 0 && AS.art == 'zweit' ? 'Anschließen' : AS.trotz ? 'Trotzdem einschalten' : 'Weiter'}</button>${n < 6 ? '<button class="lk" data-m="aueber">Einrichtung überspringen</button>' : ''}</div></div></div>`;
  $('.asl .on').scrollIntoView({ block: 'nearest', inline: 'center' });
  t.scrollTop = AS.alt == n ? o : 0; AS.alt = n;
}
const ASS = [
  async () => {
    if (AS.art != 'zweit') return;
    const hol = async () => { const h = await api('GET', 'ha'); AS.pr = h.gekoppelt ? null : h.pruefungen.find(p => !p.haupt) || null; return h; };
    if (!AS.pr) { await api('POST', 'verbund/beitreten', { code: AS.code || '' }); if (!(await hol()).gekoppelt) throw new Error(AS.pr ? '' : 'Die Kopplung hat nicht geklappt. Erzeuge am Hauptserver einen neuen Code.'); }
    else {
      if (!AS.pr.bestaetigt) await api('POST', 'verbund/pruefung/' + enc(AS.pr.id), { fingerabdruck: AS.finger || '' });
      let h; for (let i = 0; i < 4 && !(h = await hol()).gekoppelt && AS.pr && !AS.pr.gescheitert; i++) await new Promise(r => setTimeout(r, 1000));
      if (!h.gekoppelt) { if (AS.pr?.gescheitert) { const t = AS.pr.hinweis; AS.pr = null; throw new Error(t); } throw new Error(AS.pr ? 'Der Hauptserver hat noch nicht bestätigt.' : 'Die Kopplung ist abgelaufen. Erzeuge am Hauptserver einen neuen Code.'); }
    }
    await lade(); AS.n = 5;
  },
  async () => {
    if (AS.listen.size > 32) throw new Error('Mehr als 32 Listen sind nicht möglich.');
    for (const l of S0.listen) { const an = AS.listen.has(l.id); if (!an && S0.katalog.some(k => k.id == l.id) && !['werbung', 'telemetrie', 'streng', 'schad', 'umgehung'].includes(l.id)) await api('DELETE', 'listen/' + l.id); else if (l.an != an) await api('PUT', 'listen', { id: l.id, an }); }
    for (const id of AS.listen) if (!S0.listen.some(l => l.id == id)) await api('PUT', 'listen', { katalog: id });
  },
  async () => {
    const a = structuredClone(S0.aufloesung), e = AS.eigen && mitPort(AS.eigen, 53); a.modus = AS.modus; a.schnell = AS.schnell;
    if (e && !a.anbieter.some(x => x.adresse == e)) a.anbieter.push({ name: 'Eigener DNS-Server', adresse: e, tls_name: '', an: true, unverschluesselt: true });
    a.anbieter.forEach(x => x.an = AS.anb.has(ipA(x.adresse)) || x.adresse == e);
    S0.anbieter_katalog.forEach(({ text, wege, ...x }) => { if (AS.anb.has(ipA(x.adresse)) && !a.anbieter.some(y => ipA(y.adresse) == ipA(x.adresse))) a.anbieter.push({ ...x, an: true }); });
    await api('PUT', 'aufloesung', a);
  },
  async () => {
    const ziel = AS.dhcp && AS.netze.find(x => x.an && netz4(x.bereich));
    if (AS.dhcp && !ziel) throw new Error('Für DHCP muss ein IPv4-Netz ausgewählt sein.');
    if (ziel && !AS.adgw) throw new Error('Gib die Adresse des Routers an, sonst kommen die Geräte nicht ins Internet.');
    const t = AS.trotz; AS.trotz = false;
    for (const n of AS.netze) {
      if (!n.an || !n.name && !n.bereich) continue;
      const x = { id: n.id || '', name: n.name, bereich: n.bereich, vlan: +n.vlan || 0, gruppe: n.gruppe || '', trotzdem: !!t };
      if (n == ziel) x.dhcp = { stunden: 24, ...n.dhcp, an: true, von: AS.advon, bis: AS.adbis, gateway: AS.adgw }; else if (n.dhcp) x.dhcp = { ...n.dhcp, an: AS.dhcp && n.dhcp.an };
      try { const r = await api('PUT', 'netze', x); Object.assign(n, { id: r.id, bereich: r.bereich, neu: false }); } catch (e) { AS.trotz = e.message.startsWith('Es verteilt schon'); throw e; }
    }
  },
  async () => {
    const l = AS.log, alt = E0().dns.safesearch, k = 'g:kinder', dns = {};
    if (S0.gruppen.some(g => g.id == 'kinder') && AS.jug != alt.includes(k)) { dns.safesearch = AS.jug ? alt.includes('alle') ? alt : [...alt, k] : alt.filter(x => x != k); if (AS.jug && E0().dns.youtube == 'aus') dns.youtube = 'mittel'; }
    await api('PUT', 'einstellungen', { dns, erkennung: { an: AS.erk, namensserver: mitPort(AS.ns, 53) }, protokoll: /^\d+$/.test(l) ? { umfang: 'voll', speichern: true, tage: +l } : l == 'kurz' ? { umfang: 'voll', speichern: false } : { umfang: l } });
  },
  async () => { if (AS.kart) await api('PUT', 'ki', kiLies(true)); else if (S0.ki) await api('PUT', 'ki', { ...S0.ki_einstellung, an: false }); },
  async () => { await api('PUT', 'eingerichtet', { fertig: true }); }
];
async function asWeiter() {
  asLies(); const b = $('[data-m="aweiter"]'); b.disabled = true; AS.f = '';
  try {
    await ASS[AS.n](); await lade();
    if (AS.n == 6) { zeigApp(); return; }
    AS.n++;
  } catch (e) { if (!e.message && !AS.pr) return; AS.f = e.message; }
  asZeig(); if (AS.f) $('#tor .fehl').scrollIntoView({ block: 'center' });
  asWarte();
}
// Wartet beim Anschließen auf die Bestätigung am ersten Server.
async function asWarte() {
  if (AS.wartet) return; AS.wartet = true;
  while (AS.n == 0 && AS.art == 'zweit' && AS.pr?.bestaetigt && $('#tor .ass')) {
    await new Promise(r => setTimeout(r, 2000));
    try {
      const h = await api('GET', 'ha'), p = h.pruefungen.find(x => !x.haupt);
      if (AS.n || AS.art != 'zweit' || !AS.pr) break;
      if (h.gekoppelt) { AS.wartet = false; return asWeiter(); }
      if (!p || p.gescheitert) { AS.pr = null; AS.f = p?.hinweis || 'Die Kopplung ist abgelaufen. Erzeuge am ersten Server einen neuen Code.'; asZeig(); }
    } catch { /* der nächste Versuch folgt */ }
  }
  AS.wartet = false;
}

takt();
los();
