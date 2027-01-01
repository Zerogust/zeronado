// Protokoll: Filter nach Gruppe, Gerät und Kategorie, Suche und laufende Anzeige.
// Gefiltert wird auf dem Server, sonst fehlten die Treffer hinter den neuesten Zeilen.

const LOGN = 300, logLeer = () => ({ gruppe: '', geraet: '', kat: '' });
let logF = logLeer(), logT, logSelbst = merk.lies('logselbst', false);
// Woher die Antwort kam. Nur der Zwischenspeicher bekommt ein Zeichen, damit er auffällt.
const ANTW = { zwischenspeicher: 'Zwischenspeicher', selbst: 'Selbst aufgelöst', reserve: 'Reserve', anbieter: 'Anbieter', eigen: 'Eigene Einstellung' };
const logParam = mehr => new URLSearchParams({ n: LOGN, suche: such, art: filt == 'alle' ? '' : filt, ...logF, ...mehr });
const logGefiltert = () => !!(such || filt != 'alle' || logF.gruppe || logF.geraet || logF.kat);
const logLade = () => ladeLog().then(alles, x => schlecht(x.message));

// Kurzer Grund für die Zeile, der ganze Satz steht rechts.
const logGrund = l => {
  const g = l.grund || '', r = g.match(/^Regel: (.+) (?:blockiert|erlaubt), gilt /);
  return r ? 'Regel: ' + r[1] : /^(Liste|Zeit): /.test(g) ? g.replace(/, über die Weiterleitung zu .*$/, '') : g.startsWith('Internet für') ? 'Internet gesperrt' : g.startsWith('Internet-Pause') ? 'Internet-Pause' : g.startsWith('Nur erlaubte') ? 'Nur Erlaubtes ist offen' : g.replace(/[:,].*$/, '');
};
// Welche Regel heute gilt, gerechnet wie auf dem Server. Gewinnt eine mit Uhrzeit, bleibt es offen.
const logRegel = l => {
  const d = ger(l.geraet) || { id: l.geraet, g: '' }; let hoch = -1, x = null;
  for (const r of regeln) {
    const s = r.an ? stufe(r.wer, d) : -1, dom = r.art == 'dom'; if (s < 0) continue;
    if (dom ? l.domain != r.dom && !l.domain.endsWith('.' + r.dom) : !r.kat.includes(l.kat) && !r.dienst.includes(l.dienst)) continue;
    const p = s * 8 + (dom ? 4 : r.dienst.includes(l.dienst) ? 2 : 0) + (r.tat == 'e' ? 1 : 0); if (p > hoch) { hoch = p; x = r; }
  }
  return x && !zeitweise(x) ? x : null;
};
// Hat sich seit der Anfrage etwas geändert? 'e' heißt jetzt frei, 'b' jetzt gesperrt.
const logNeu = l => {
  const b = l.weg == 'blockiert'; if (b && frei(l.domain)) return 'e';
  if (pauseBis() || ger(l.geraet)?.pause || /^Internet/.test(l.grund)) return '';
  const r = logRegel(l); if (!r || (r.tat == 'b') == b) return '';
  return r.tat == 'e' && r.art != 'dom' && !/^(Regel|Nur erlaubte|Hausaufgaben)/.test(l.grund) ? '' : r.tat; // ein erlaubter Dienst hebt keine Liste auf
};
const logZu = l => (logNeu(l) || (l.weg == 'blockiert' ? 'b' : 'e')) == 'b';
const logErg = l => l.weg == 'blockiert' ? logNeu(l) == 'e' ? 'Blockiert, jetzt frei' : 'Blockiert' : l.ergebnis == 'NXDOMAIN' ? 'Gibt es nicht' : l.ergebnis != 'NOERROR' ? 'Fehlgeschlagen' : logNeu(l) == 'b' ? 'Erlaubt, jetzt gesperrt' : 'Erlaubt';
const logUrteil = l => { const b = l.weg == 'blockiert', ok = l.ergebnis == 'NOERROR'; return `<span class="urt ${b ? 'b' : ok ? 'erl' : ''}">${I(b ? 'stop' : ok ? 'ok' : 'x')}${logErg(l)}</span>`; };
// Ein Gerät fragt meist gleichzeitig nach IPv4 und IPv6. Das ist eine Zeile.
const logReihen = () => logBuendel(L.filter(l => logSelbst || logF.geraet == l.geraet || !SELBST({ id: l.geraet })));
function logBuendel(liste) {
  const aus = [], letzte = new Map();
  for (const l of liste) {
    const k = [l.domain, l.geraet, l.unterwegs, logErg(l)].join('|'), v = letzte.get(k);
    if (v && v[0].zeit - l.zeit < 5000) v.push(l); else { const n = [l]; letzte.set(k, n); aus.push(n); }
  }
  return aus;
}
const logTypen = nr => [...new Set((logReihen().find(n => n.some(l => l.nr === nr)) || []).map(l => l.typ))].join(', ');
// Nur wo ein Tippen auch etwas bewirkt, steht hinten ein Knopf.
const logKnopf = l => SELBST({ id: l.geraet }) || /^Internet/.test(l.grund) || l.weg != 'blockiert' && l.ergebnis != 'NOERROR' || !logWer(l).length ? '' : `<button class="lzq" data-m="lq" data-w="${l.nr}" aria-label="${esc(l.domain)} ${logZu(l) ? 'freigeben' : 'sperren'}">${logZu(l) ? 'Freigeben' : 'Sperren'}</button>`;
const logZeile = n => {
  const l = n[0], b = l.weg == 'blockiert', d = ger(l.geraet), wer = l.geraet ? esc(gname(l.geraet)) : 'Ohne Angabe', je = {};
  n.forEach(x => je[x.typ] = (je[x.typ] || 0) + 1);
  const mal = Math.max(...Object.values(je)), weg = l.unterwegs ? '<small class="uwz">unterwegs</small>' : '';
  const aw = (n.find(x => x.weg != 'zwischenspeicher') || l).weg, cache = aw == 'zwischenspeicher'; // zwei Anfragen, nur eine gemerkt: gilt als nachgefragt
  return `<div class="lzw ${darfRegeln() ? 'mq' : ''}"><button class="lg lz ${b ? 'b' : ''} ${n.some(x => x.nr === wahl) ? 'on' : ''}" data-l="${l.nr}"><span class="m num">${new Date(l.zeit).toLocaleTimeString(LOC)}</span><span class="qn" title="${esc(l.domain + (l.kat ? ', ' + l.kat : ''))}">${FI(KATS[l.kat] || 'globe', kf(l.kat))}<span class="cut">${esc(l.domain)}<small class="nurhandy">${wer}${l.unterwegs ? ', unterwegs' : ''}${cache ? ', ' + I('blitz') + 'Zwischenspeicher' : ''}${b && l.grund ? ', ' + esc(logGrund(l)) : ''}</small></span>${mal > 1 ? `<small class="uwz">${mal}-mal</small>` : ''}</span><span class="m cut" title="${esc(l.dienst || '')}">${esc(l.kat || '')}</span><span class="qn">${FI(d?.sy || 'globe', gfarbe(d))}<span class="cut">${wer}</span>${weg}</span><span class="aw ${cache ? 'ca' : ''}" ${b ? `title="${esc(grundText(l.grund))}"` : ''}>${cache ? I('blitz') : ''}<span class="cut">${b ? esc(logGrund(l)) : ANTW[aw] || ''}</span></span>${logUrteil(l)}</button>${darfRegeln() ? logKnopf(l) : ''}</div>`;
};
// Die laufende Liste reicht über Mitternacht zurück, deshalb steht der Tag dazwischen.
const logListe = (l = logReihen()) => {
  const g = new Date(); let tag = g.toDateString(); g.setDate(g.getDate() - 1);
  return l.map(n => { const d = new Date(n[0].zeit), t = d.toDateString(), neu = t != tag && !logTag; tag = t; return (neu ? `<div class="ltag">${t == g.toDateString() ? 'Gestern, ' : ''}${d.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' })}</div>` : '') + logZeile(n); }).join('');
};

function logFilter(zeitraum) {
  const wahlf = (id, name, alle, inhalt) => `<select class="feld ${logF[id] ? 'an' : ''}" data-lf="${id}" aria-label="${name}"><option value="">${alle}</option>${inhalt}</select>`;
  const gr = S0.gruppen || [], g = logF.gruppe, nachName = (a, b) => a[1].localeCompare(b[1], SPRACHE, { numeric: true });
  const da = D.filter(d => !g || (g == '-' ? !d.g : d.g == g)).map(d => [d.id, d.name, d.g]);
  // Alte Adressen kennt nur das Protokoll selbst.
  for (const id of new Set([logF.geraet, ...(g ? [] : L.map(l => l.geraet))])) if (id && !da.some(d => d[0] == id)) da.push([id, gname(id), ger(id)?.g || '']);
  da.sort(nachName);
  const teil = (t, l) => l.length ? `<optgroup label="${esc(t)}">${optl(l, logF.geraet)}</optgroup>` : '';
  const geraete = g || !gr.length ? optl(da, logF.geraet) : gr.map(x => teil(x.name, da.filter(d => d[2] == x.id))).join('') + teil('Ohne Gruppe', da.filter(d => !G[d[2]]));
  const kats = [...(S0.kategorien || [])].sort((a, b) => a.localeCompare(b, SPRACHE)).map(k => [k, k]);
  return `<div class="lfi" role="group" aria-label="Protokoll filtern"><div><label class="lsu"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/></svg><input class="feld" id="lsuch" value="${esc(such)}" placeholder="Domain oder Gerät suchen" aria-label="Domain oder Gerät suchen" autocomplete="off" spellcheck="false"></label>
<div class="fwahl">${[['alle', 'Alle'], ['b', 'Blockiert'], ['e', 'Erlaubt']].map(f => `<button data-f="${f[0]}" aria-pressed="${filt == f[0]}">${f[1]}</button>`).join('')}</div></div>
<div>${gr.length && !mitglied() ? wahlf('gruppe', 'Gruppe', 'Alle Gruppen', optl([...gr.map(x => [x.id, x.name]), ...(admin() ? [['-', 'Ohne Gruppe']] : [])], g)) : ''}${D.length > 1 ? wahlf('geraet', 'Gerät', 'Alle Geräte', geraete) : ''}${wahlf('kat', 'Kategorie', 'Alle Kategorien', optl([...kats, ['-', 'Ohne Kategorie']], logF.kat))}${zeitraum}${admin() ? `<button class="btn lsel" data-m="lselbst" aria-pressed="${logSelbst}" title="Zum Beispiel, wenn er Blocklisten lädt oder die KI fragt">${I(logSelbst ? 'ok' : 'server')}Auch Anfragen des Servers</button>` : ''}${logGefiltert() || logTag ? `<button class="btn" data-m="lweg">${I('x')}Filter aufheben</button>` : ''}</div></div>`;
}

const logStand = () => logTag ? L.length >= LOGN ? `Die letzten ${LOGN} passenden Anfragen dieses Tages` : zahlw(L.length, 'Anfrage', 'Anfragen') : liveAn ? 'Neue Anfragen erscheinen oben' : 'Angehalten';
function logSeite() {
  const zeilen = logReihen(), eigene = L.length && !zeilen.length;
  const tage = admin() ? S0.protokoll_tage : [], heuteT = new Date().toLocaleDateString('sv-SE'), aus = admin() && E0().protokoll.umfang == 'aus';
  return `<div class="titel ltit"><h1>Protokoll</h1><span class="m s" id="livet" role="status">${logStand()}</span><div class="rechts">${logTag ? '' : tempoWahl()}${tage.length ? `<a class="btn" href="api/protokoll/export${logTag ? '?tag=' + logTag : ''}" download>Als Tabelle laden</a>` : ''}</div></div>
${aus ? '<p class="hold rahmen">Das Protokoll ist ausgeschaltet. Ändern kannst du das unter „Einstellungen“.</p>' : ''}${logFilter(tage.length ? `<select class="feld ${logTag ? 'an' : ''}" id="logtag" aria-label="Zeitraum">${optl([['', 'Laufend'], ...tage.map(t => [t, t == heuteT ? 'Heute, ganzer Tag' : new Date(t + 'T12:00').toLocaleDateString(LOC, { weekday: 'short', day: 'numeric', month: 'long' })])], logTag)}</select>` : '')}${such ? suchTreffer() : ''}
<div class="lg gk ${darfRegeln() ? 'mq' : ''}"><span>Zeit</span><span>Domain</span><span>Kategorie</span><span>Gerät</span><span>Grund oder Quelle</span><span>Ergebnis</span></div><div id="lzs">${logListe(zeilen)}</div><p class="leer ${zeilen.length ? '' : 'da'}">${eigene ? 'Hier stehen gerade nur Anfragen des Servers selbst.' : logGefiltert() ? 'Keine Anfrage passt zu deinen Filtern.' : 'Hier stehen noch keine Anfragen.'}</p>`;
}

const livetext = t => { const e = $('#livet'); if (e && e._t != t) e.textContent = e._t = t; };
async function logHolen() {
  const s = $('#lzs'); if (!s || !S0 || seite != 'log' || logTag || document.hidden) return;
  if (!liveAn) return livetext('Angehalten');
  if (s.matches(':hover,:focus-within') || $('#haupt').scrollTop > 80) return livetext('Wartet, solange du in der Liste liest');
  livetext('Neue Anfragen erscheinen oben');
  const kenn = String(logParam());
  try {
    // Nach einem Neustart zählt der Server neu, deshalb ab und zu alles holen.
    if (++leerlauf > 10) { leerlauf = 0; await ladeLog(); if (seite == 'log' && !logTag && $('#lzs')) $('#lzs').innerHTML = logListe(); return; }
    const l = await api('GET', 'protokoll?' + logParam({ nach: L[0]?.nr || 0 }));
    if (!l.length || kenn != logParam() || seite != 'log' || logTag || !$('#lzs')) return;
    leerlauf = 0; L = [...l, ...L].filter((x, i) => i < LOGN || x.nr === wahl);
    $('#lzs').innerHTML = logListe(); $('#haupt .leer')?.classList.toggle('da', !$('#lzs').firstChild);
  } catch { /* der große Abruf meldet Störungen */ }
}

// Von einer Anfrage oder einem Gerät aus gleich passend filtern
const logNur = l => `<div class="ab"><h3>Im Protokoll nur zeigen</h3><div class="ch">${[['suche', l.domain, 'Diese Domain', 'globe'], ...(l.geraet ? [['geraet', l.geraet, gname(l.geraet), ger(l.geraet)?.sy || 'globe']] : []), ...(l.kat ? [['kat', l.kat, l.kat, KATS[l.kat] || 'globe']] : [])].map(x => `<button data-m="lnur" data-w="${esc(x[0] + '|' + x[1])}">${I(x[3])}${esc(x[2])}</button>`).join('')}</div></div>`;

// Direkt aus dem Protokoll sperren oder freigeben. Ziel ist erst das Gerät, dann die Gruppe, dann alle.
let LT = { nr: null }, ltLauf = false;
const logWer = l => { const d = ger(l.geraet); return [...(d && !d.neu && d.ips?.length ? [['d:' + d.id, d.name, d.sy]] : []), ...(d?.g && S0.gruppen.some(g => g.id == d.g) ? [['g:' + d.g, 'Gruppe ' + G[d.g], 'leute']] : []), ...(admin() ? [['alle', 'Alle Geräte', 'home']] : [])]; };
const logDienst = l => l.dienst && S0.dienste.some(d => d.name == l.dienst) ? l.dienst : '';
const logWas = l => [['dom|' + l.domain, l.domain, 'globe'], ...(l.haupt && l.haupt != l.domain ? [['dom|' + l.haupt, 'Alles von ' + l.haupt, 'globe']] : []), ...(logDienst(l) ? [['dienst|' + l.dienst, 'Dienst ' + l.dienst, KATS[l.kat] || 'globe']] : [])];
// Ein Dienst hat viele Domains, gesperrt wird er besser als Ganzes. Was auf einer Liste steht, gibt nur die Domain selbst frei.
const logVor = (l, tat) => logDienst(l) && (tat == 'b' || /^(Regel|Nur erlaubte|Hausaufgaben)/.test(l.grund) && logRegel(l)?.art != 'dom') ? 'dienst|' + l.dienst : 'dom|' + l.domain;
const logTun = l => {
  const wer = logWer(l); if (!darfRegeln() || SELBST({ id: l.geraet }) || !wer.length) return '';
  const tat = logZu(l) ? 'e' : 'b', f = admin() && frei(l.domain), ch = (m, liste, an) => `<div class="ch">${liste.map(x => `<button data-m="${m}" data-w="${esc(x[0])}" aria-pressed="${x[0] == an}">${I(x[2])}<span>${esc(x[1])}</span></button>`).join('')}</div>`;
  if (LT.nr !== l.nr) LT = { nr: l.nr, was: logVor(l, tat), wer: wer[0][0] };
  return `<div class="ab ltu"><h3>Sperren oder freigeben</h3><h4>Was</h4>${ch('ltw', logWas(l), LT.was)}<h4>Für wen</h4>${ch('ltz', wer, LT.wer)}<div class="zeile"><button class="btn ${tat == 'b' ? 'h' : ''}" data-m="ltu" data-w="b">${I('stop')}Sperren</button><button class="btn ${tat == 'e' ? 'h' : ''}" data-m="ltu" data-w="e">${I('ok')}Freigeben</button></div><div class="ltm">${f ? `<button class="lk" data-weg="${esc(f.domain)}">Freigabe für alle zurücknehmen</button>` : admin() && tat == 'e' ? `<button class="lk" data-fr="10" data-qq="${esc(l.domain)}">10 Minuten für alle freigeben</button>` : ''}<button class="lk" data-m="ltr">Nur zu bestimmten Zeiten</button></div></div>`;
};
async function logSetze(l, tat, was, wer) {
  if (ltLauf) return; ltLauf = true;
  try {
    const i = was.indexOf('|'), dom = was.slice(0, i) == 'dom', x = was.slice(i + 1), e = tat == 'e';
    // Eine Regel genau dafür wird umgestellt, statt eine zweite dagegenzusetzen.
    const alt = regeln.find(r => r.aend && !r.andere && !zeitweise(r) && r.wer.length == 1 && r.wer[0] == wer && (dom ? r.art == 'dom' && r.dom == x : r.art == 'kat' && !r.kat.length && r.dienst.length == 1 && r.dienst[0] == x));
    let neu; if (!await tu(async () => { neu = await api('PUT', 'regeln', roh(alt ? { ...alt, tat, an: true } : { id: '', tat, art: dom ? 'dom' : 'kat', kat: [], dienst: dom ? [] : [x], dom: dom ? x : '', wer: [wer], von: '', bis: '', tage: [], an: true })); })) return;
    const zur = () => alt ? api('PUT', 'regeln', roh(alt)) : api('DELETE', 'regeln/' + neu.id);
    // Eine genauere Regel, ein Zeitkonto oder eine Pause kann stärker sein. Dann steht das da.
    const p = ger(l.geraet) ? await api('GET', 'pruefen?' + new URLSearchParams({ geraet: l.geraet, domain: l.domain })).catch(() => null) : null;
    sag(p && p.blockiert == e ? `Gespeichert, aber ${l.domain} bleibt für ${gname(l.geraet)} ${e ? 'gesperrt' : 'offen'}. ${grundText(p.grund)}` : `${x} ist für ${wname(wer)} ${e ? 'freigegeben' : 'gesperrt'}`, zur);
  } finally { ltLauf = false; }
}
const PM = {
  lq: w => { const l = L.find(x => x.nr == w), z1 = l && logWer(l)[0]; if (!z1) return; const tat = logZu(l) ? 'e' : 'b'; if (z1[0][0] != 'd') waehle(l.nr); else logSetze(l, tat, logVor(l, tat), z1[0]); }, // ohne eigenen Namen träfe es gleich viele
  ltw: w => { LT.was = w; alles(); },
  ltz: w => { LT.wer = w; alles(); },
  ltu: w => { const l = L.find(x => x.nr == LT.nr); if (l) logSetze(l, w, LT.was, LT.wer); },
  ltr: () => { const l = L.find(x => x.nr == LT.nr), i = LT.was.indexOf('|'), x = LT.was.slice(i + 1); if (l) neueRegel({ tat: logZu(l) ? 'e' : 'b', ...(LT.was.startsWith('dom|') ? { art: 'dom', dom: x } : { dienst: [x] }), wer: [LT.wer], von: '20:00', bis: '06:00' }); },
  lselbst: () => { logSelbst = !logSelbst; merk.setze('logselbst', logSelbst); wahl = null; alles(); $('[data-m=lselbst]')?.focus(); },
  lweg: () => { logF = logLeer(); logTag = ''; filt = 'alle'; such = ''; $('#such').value = ''; logLade().then(() => $('#lsuch')?.focus()); },
  lnur: w => {
    const i = w.indexOf('|'), k = w.slice(0, i), v = w.slice(i + 1);
    if (seite != 'log') { such = ''; filt = 'alle'; logF = logLeer(); }
    if (k == 'suche') such = v; else logF[k] = v;
    if (k == 'geraet') logF.gruppe = '';
    $('#such').value = such;
    if (seite != 'log') geh('log'); else { schliesse(); logLade(); }
  }
};
document.addEventListener('change', e => {
  const t = e.target, k = t.dataset?.lf; if (!S0 || !k && t.id != 'logtag') return;
  // suche.js nimmt der Auswahl den Fokus. Wer mit der Tastatur arbeitet, bekommt ihn zurück.
  const tast = t.matches(':focus-visible'), wo = k ? `[data-lf=${k}]` : '#logtag', danach = () => { if (tast && document.activeElement == document.body) $(wo)?.focus({ preventScroll: true }); };
  if (!k) { logTag = t.value; wahl = null; logLade().then(danach); return; }
  logF[k] = t.value; wahl = null;
  if (k == 'gruppe' && t.value && logF.geraet && (ger(logF.geraet)?.g || '-') != t.value) logF.geraet = '';
  logLade().then(danach);
});
document.addEventListener('input', e => {
  if (e.target.id != 'lsuch' || !S0) return;
  such = e.target.value; $('#such').value = such; wahl = null;
  clearTimeout(logT); logT = setTimeout(logLade, 250);
});
