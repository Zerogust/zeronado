// KI anbinden, festlegen was hinausgeht, und die Listen mit ihr pflegen.
// Ergänzt mehr.js.

const kiKat = id => S0.ki_katalog.find(x => x.id == id) || S0.ki_katalog[0];
const kiArt = () => S0.ki_anbieter;
const geld = x => x.toLocaleString(LOC, { maximumFractionDigits: 2 });

function kiFelder(k, art) {
  const a = kiKat(art), gleich = kiArt() == a.id, frei = a.lokal || a.id == 'eigen';
  setTimeout(() => mwStart(a.id));
  return `<label class="lab">Dienst<select class="feld" id="kart">${optl(S0.ki_katalog.map(x => [x.id, x.name]), a.id)}</select></label>
<p class="m s kitx">${esc(a.text)} ${esc(a.daten)}</p>
<label class="lab" ${frei ? '' : 'hidden'}>Adresse<input class="feld" id="kadr" value="${esc(gleich && k.adresse ? k.adresse : a.adresse)}" placeholder="https://…/v1" autocomplete="off" spellcheck="false"></label>
<label class="lab">API-Schlüssel${gleich && S0.ki_schluessel ? ', leer lassen zum Behalten' : frei ? ', falls nötig' : ''}<input class="feld" id="kkey" type="password" autocomplete="off"></label>
${a.konto && !(gleich && S0.ki_schluessel) ? `<p class="m s kitx">Einen Schlüssel bekommst du bei <a href="${esc(a.konto)}" target="_blank" rel="noreferrer">${esc(new URL(a.konto).hostname)}</a>. ${S0.server_rolle?.rolle == 'haupt' ? 'Dein Nebenserver bekommt ihn verschlüsselt mit.' : 'Er wird auf diesem Server gespeichert.'}</p>` : ''}
<input type="hidden" id="kmod" value="${esc(mwWert(k, a, gleich))}"><div id="mw" class="mw">${mwInnen(a.id, mwWert(k, a, gleich))}</div>`;
}

// Modellauswahl. Sie zeichnet nur sich selbst neu, damit die übrigen Eingaben
// stehen bleiben.
let MW = { dienst: '', auf: false, laedt: false, fehler: '', such: '', zeig: 'tipp', von: '', ord: 'rang', n: 40, wert: null };
const mwWert = (k, a, gleich) => MW.wert?.dienst == a.id ? MW.wert.id : gleich && k.modell ? k.modell : a.id == 'anthropic' ? 'claude-opus-5-6' : '';
// Grob gerechnet mit 3.000 Wortteilen je Frage und 1.000 je Antwort.
const mwKost = m => m.preis ? (3000 * m.ein + 1000 * m.aus) / 1e4 : Infinity;
const mwPreis = m => !m.preis ? '' : !mwKost(m) ? 'kostenlos' : mwKost(m) < .01 ? 'unter 0,01 $' : mwKost(m).toLocaleString(LOC, { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + ' $';
const mwName = m => m.name || m.id;
const mwNeu = m => m.id.startsWith('~');
const mwStreng = () => MW.dienst == 'openrouter' && !S0.ki_einstellung.speicherung_erlaubt;
const mwAlle = () => mwStreng() ? kiM.filter(m => m.ohne_speicherung) : kiM;

// Höchstens vier Empfehlungen, aus Beliebtheit, Preis und Vergleichstest.
function mwTipps() {
  const l = mwAlle().filter(m => m.json && m.preis && m.rang && !m.bis && !mwNeu(m)), aus = [];
  const nimm = (t, m) => { if (m && !aus.some(x => x[1].id == m.id)) aus.push([t, m]); };
  const klug = x => x.filter(m => m.klug).sort((a, b) => b.klug - a.klug || mwKost(a) - mwKost(b))[0];
  nimm('Beliebt und günstig', l.find(m => mwKost(m) && mwKost(m) <= .5));
  nimm('Viel Können für wenig Geld', klug(l.filter(m => mwKost(m) && mwKost(m) <= .5)));
  nimm('Besonders klug', klug(l.filter(m => m.rang <= 150)));
  nimm('Kostenlos', l.find(m => !mwKost(m)));
  return aus;
}
function mwTreffer() {
  const w = MW.such.toLowerCase().split(/\s+/).filter(Boolean);
  const l = mwAlle().filter(m => (!MW.von || m.von == MW.von) && (MW.zeig != 'frei' || m.preis && !mwKost(m)) && w.every(x => `${m.id} ${m.name || ''} ${m.von || ''}`.toLowerCase().includes(x)));
  const o = { rang: (a, b) => (a.rang || 1e9) - (b.rang || 1e9), preis: (a, b) => mwKost(a) - mwKost(b), klug: (a, b) => (b.klug || 0) - (a.klug || 0), neu: (a, b) => (b.seit || 0) - (a.seit || 0) }[MW.ord];
  return MW.dienst == 'openrouter' ? l.sort(o) : l;
}
const mwZeile = (m, t, tun = 'mwnimm', jetzt = $('#kmod')?.value) => {
  const da = jetzt == m.id, u = [m.von && 'Von ' + m.von, mwNeu(m) ? 'immer die neueste Fassung' : m.seit && 'seit ' + new Date(m.seit * 1000).toLocaleDateString(LOC, { month: 'short', year: 'numeric' }), m.klug && 'Können ' + m.klug, m.bis && 'nur noch bis ' + new Date(m.bis).toLocaleDateString(LOC)].filter(Boolean).join(', ');
  return `<button type="button" class="mwz" data-m="${tun}" data-w="${esc(m.id)}" aria-pressed="${da}">${t ? `<em>${esc(t)}</em>` : ''}<b>${esc(mwName(m))}</b><i class="num">${mwPreis(m)}</i><small>${esc(u || (m.name && m.name != m.id ? m.id : ''))}</small></button>`;
};
function mwListe() {
  const s = MW.such.trim(), or = MW.dienst == 'openrouter', tipp = or && MW.zeig == 'tipp' && !s;
  if (tipp) return (mwTipps().map(([t, m]) => mwZeile(m, t)).join('') || '<p class="m s">Gerade gibt es keine Empfehlung. Sieh unter „Alle“ nach.</p>');
  const l = mwTreffer(), eigen = s && !/\s/.test(s) && !kiM.some(m => m.id == s);
  return (l.slice(0, MW.n).map(m => mwZeile(m)).join('') || '<p class="m s">Dazu gibt es kein Modell.</p>') + (l.length > MW.n ? `<button type="button" class="lk" data-m="mwmehr">Weitere ${z(Math.min(40, l.length - MW.n))} von ${z(l.length)} zeigen</button>` : '') + (eigen ? `<button type="button" class="lk" data-m="mwnimm" data-w="${esc(s)}">„${esc(s)}“ als Kennung verwenden</button>` : '');
}
function mwFuss() {
  if (MW.dienst != 'openrouter') return '';
  const n = kiM.length - mwAlle().length;
  return `<p class="m s">Preise für 100 Fragen, grob gerechnet. „Können“ sind Punkte im Vergleichstest von Artificial Analysis.${MW.zeig == 'frei' ? ' Kostenlose Modelle sind begrenzt und antworten nicht immer.' : ''}${n ? ` ${zahlw(n, 'Modell ist', 'Modelle sind')} ausgeblendet, weil dort kein Anbieter bekannt ist, der nichts speichert. Das änderst du unter Einstellungen, KI.` : ''}</p>`;
}
function mwInnen(dienst, id = $('#kmod')?.value ?? '') {
  const w = MW.dienst == dienst && kiM.find(m => m.id == id), da = MW.dienst == dienst && kiM.length, or = dienst == 'openrouter';
  const kopf = `<span class="mwl" id="mwt">Modell</span><button type="button" class="mwk" data-m="mwauf" aria-expanded="${!!(MW.auf && da)}" aria-labelledby="mwt mwn"><span id="mwn"><b>${esc(w ? mwName(w) : id || 'Noch keins gewählt')}</b>${w ? `<small>${esc([w.von && 'Von ' + w.von, w.preis && (mwKost(w) ? `etwa ${mwPreis(w)} je 100 Fragen` : 'kostenlos')].filter(Boolean).join(', ') || w.id)}</small>` : ''}</span>${I('pfeil')}</button>${w && or && !w.json ? '<p class="hold mwh">Dieses Modell hält sich nicht sicher an eine feste Antwortform. Regelvorschläge und die Listenpflege können damit scheitern.</p>' : ''}`;
  if (MW.laedt) return kopf + '<p class="m s" role="status">Modelle werden geladen …</p>';
  if (!da) return kopf + `${MW.dienst == dienst && MW.fehler ? `<p class="fehl" role="alert">${esc(MW.fehler)}</p>` : ''}<div class="mwe"><button type="button" class="btn" data-m="mwlad">Modelle laden</button><button type="button" class="lk" data-m="mwtipp">Kennung eintippen</button></div>`;
  if (!MW.auf) return kopf;
  const von = [...new Set(mwAlle().map(m => m.von).filter(Boolean))].sort((a, b) => a.localeCompare(b, SPRACHE));
  return `${kopf}<div class="mwa"><input class="feld" id="mws" type="search" value="${esc(MW.such)}" placeholder="${z(mwAlle().length)} Modelle durchsuchen" aria-label="Modelle durchsuchen" autocomplete="off" spellcheck="false">
${or ? `<div class="seg" role="group" aria-label="Auswahl eingrenzen">${[['tipp', 'Empfohlen'], ['alle', 'Alle'], ['frei', 'Kostenlos']].map(([k, t]) => `<button type="button" data-m="mwzeig" data-w="${k}" class="${MW.zeig == k ? 'on' : ''}" aria-pressed="${MW.zeig == k}">${t}</button>`).join('')}</div><div class="mwf" ${MW.zeig == 'tipp' && !MW.such ? 'hidden' : ''}><select class="feld" id="mwv" aria-label="Hersteller">${optl([['', 'Alle Hersteller'], ...von.map(v => [v, v])], MW.von)}</select><select class="feld" id="mwo" aria-label="Sortierung">${optl([['rang', 'Beliebte zuerst'], ['preis', 'Günstige zuerst'], ['klug', 'Kluge zuerst'], ['neu', 'Neue zuerst']], MW.ord)}</select></div>` : ''}
<div class="mwx" id="mwx">${mwListe()}</div><div id="mwu">${mwFuss()}</div></div>`;
}
const mwZeichne = () => { const e = $('#mw'); if (e) e.innerHTML = mwInnen($('#kart').value); };
const mwNurListe = () => { MW.n = 40; if ($('.mwf')) $('.mwf').hidden = MW.zeig == 'tipp' && !MW.such.trim(); $('#mwx').innerHTML = mwListe(); $('#mwx').scrollTop = 0; $('#mwu').innerHTML = mwFuss(); };
async function mwLade() {
  const d = $('#kart').value, a = kiKat(d), frei = a.lokal || d == 'eigen', s = $('#kkey').value.trim();
  if (MW.laedt) return;
  kiM = []; Object.assign(MW, { dienst: d, laedt: true, fehler: '', such: '', von: '', n: 40 }); mwZeichne();
  let l = [], f = '';
  try {
    if (!frei && d != 'openrouter' && !s && !(S0.ki_schluessel && kiArt() == d)) throw new Error('Trage zuerst den API-Schlüssel ein.');
    l = await api('POST', 'ki/modelle', { art: d == 'anthropic' ? d : 'openai', adresse: d == 'anthropic' ? '' : frei ? $('#kadr').value.trim() : a.adresse, ...(d == 'openrouter' ? {} : { schluessel: s }) }) || [];
    if (!l.length) throw new Error('Der Dienst nennt keine passenden Modelle.');
  } catch (e) { f = e.message; }
  mwFertig(d, l, f);
}
function mwFertig(d, l, f) {
  MW.laedt = false;
  if (!$('#kart')) { kiM = l; MW.fehler = f; if (seite == 'einst' && einT == 'ki' && !form) alles(true); return; }
  if ($('#kart').value != d) { mwZeichne(); return mwStart($('#kart').value); } // inzwischen umgeschaltet
  kiM = l; MW.fehler = f; MW.auf = !f && (d == 'openrouter' || !$('#kmod').value); mwZeichne();
}
// Empfehlungen direkt auf der Seite, ein Klick stellt um.
async function mwTippLade() {
  if (MW.laedt || MW.dienst == 'openrouter' && (kiM.length || MW.fehler)) return;
  kiM = []; Object.assign(MW, { dienst: 'openrouter', laedt: true, fehler: '' });
  let l = [], f = '';
  try { l = await api('POST', 'ki/modelle', { art: 'openai', adresse: kiKat('openrouter').adresse }) || []; } catch (e) { f = e.message; }
  mwFertig('openrouter', l, f);
}
function kiTipps(k) {
  if (neben()) return '';
  setTimeout(mwTippLade);
  const da = MW.dienst == 'openrouter' && kiM.length, m = da && kiM.find(x => x.id == k.modell);
  const warn = da && mwStreng() && !m?.ohne_speicherung ? '<p class="hold">Für dein Modell ist kein Anbieter bekannt, der nichts speichert. Es antwortet deshalb wahrscheinlich nicht. Nimm ein anderes, zum Beispiel eine Empfehlung.</p>' : '';
  return `<h2 class="zw">Empfohlene Modelle</h2>${warn}${da ? `<div class="mwx mws">${mwTipps().map(([t, x]) => mwZeile(x, x.id == k.modell ? t + ', gerade eingestellt' : t, 'mwjetzt', k.modell)).join('')}</div>${mwFuss()}` : `<p class="m s">${MW.fehler ? esc(MW.fehler) : 'Werden geladen …'}</p>`}`;
}
// Lädt von selbst, wenn dafür nichts mehr fehlt.
function mwStart(d) {
  if (!$('#mw') || MW.laedt || MW.dienst == d && (kiM.length || MW.fehler)) return;
  if (d == 'openrouter' || S0.ki_schluessel && kiArt() == d || kiKat(d).lokal && S0.ki && kiArt() == d) mwLade();
}
function kiLies(an) {
  const a = kiKat($('#kart').value), s = $('#kkey').value.trim(), frei = a.lokal || a.id == 'eigen', da = S0.ki_schluessel && kiArt() == a.id;
  if (an && !$('#kmod').value.trim()) throw new Error('Wähle noch ein Modell aus.');
  if (an && !frei && !s && !da) throw new Error(`Trage den API-Schlüssel ein, ohne ihn antwortet ${a.name} nicht.`);
  const adresse = a.id == 'anthropic' ? '' : frei ? $('#kadr').value.trim() : a.adresse;
  return { ...S0.ki_einstellung, an, art: a.id == 'anthropic' ? a.id : 'openai', adresse, modell: $('#kmod').value.trim(), ...(s ? { schluessel: s } : {}) };
}

// Was hinausgeht, einzeln abwählbar. In „ohne“ steht, was hierbleibt.
const KIDATEN = [['geraete', 'Geräte', 'Damit sie weiß, was mit „Mias Tablet“ gemeint ist.'], ['gruppen', 'Gruppen', 'Zum Beispiel für „Kinder ab 20 Uhr“.'], ['netze', 'Netze', 'Zum Beispiel für „im Gäste-WLAN“.'], ['regeln', 'Deine Regeln', 'Damit sie nichts vorschlägt, was es schon gibt.'], ['uhrzeit', 'Uhrzeit und Wochentag', 'Für Fragen wie „noch eine Stunde“.'], ['grund', 'Ob und warum etwas blockiert ist', 'Wird beim Erklären einer Domain benutzt.']];
const kiDaten = k => KIDATEN.map(([id, t, x]) => ez(t, x, sw(!k.ohne.includes(id), 'kid', id, t))).join('');

function kiEinst() {
  const k = S0.ki_einstellung, a = kiKat(S0.ki_anbieter);
  return `<p class="m">Erklärt dir Domains, schlägt Regeln vor und hilft auf Wunsch, die Listen zu pflegen.</p>${ez(k.an ? 'Angebunden: ' + esc(a.name) : 'Nicht angebunden', k.an ? 'Modell ' + esc(k.modell) : 'Es geht nichts nach außen.', `<span class="zeile"><button class="btn ${k.an ? '' : 'h'}" data-m="kiauf">${k.an ? 'Ändern' : 'KI anbinden'}</button>${k.an ? '<button class="btn" data-m="kitest">Testen</button><button class="btn" data-m="kiaus">Ausschalten</button>' : ''}</span>`)}${k.an && a.id == 'openrouter' ? kiTipps(k) : ''}${k.an ? `<h2 class="zw">Was die KI tun darf</h2>${kiSch('erklaeren', 'Domains erklären', 'Der Name der Domain geht immer mit, sonst gäbe es nichts zu erklären. Welches Gerät gefragt hat, geht nicht mit.' + (k.anonym ? ' Domains aus deinem Heimnetz bleiben hier.' : ''))}${kiSch('fragen', 'Fragen beantworten und Regeln vorschlagen', 'Deine Frage geht mit, dazu was du unten auswählst. Jeden Vorschlag bestätigst du selbst.')}${kiSch('waechter', 'Auffälligkeiten einordnen', 'Fällt ein Gerät auf, gehen seine Art und die auffälligen Domains mit. Sein Name bleibt hier.')}${ez('Listen pflegen', 'Findet Werbung, die keine Liste kennt, und Sperren, die stören.', '<button class="btn" data-m="pfauf">Unter „Listen“ einstellen</button>')}
<h2 class="zw">Was dabei hinausgeht</h2>${kiSch('anonym', 'Namen ersetzen', `Die KI bekommt Nummern statt Namen, zurückübersetzt wird hier.<span class="anon"><s>Mias Tablet</s>${I('pfeil')}<b>Gerät 1</b></span><span class="anon"><s>Gruppe Kinder</s>${I('pfeil')}<b>Gruppe 1</b></span>`)}${k.anonym ? '' : '<p class="hold">Gerade gehen die echten Namen deiner Geräte, Gruppen und Netze mit.</p>'}${auf('kidat', `Was die KI erfährt, ${KIDATEN.length + 2 - k.ohne.filter(x => KIDATEN.some(y => y[0] == x)).length - !k.zahlen - !k.domains} von ${KIDATEN.length + 2}`, `${kiDaten(k)}${kiSch('zahlen', 'Nutzungszahlen von heute', 'Anfragen und Kategorien je Gerät, für Fragen wie „Was macht der Fernseher so viel?“.')}${kiSch('domains', 'Meistgefragte Domains von heute', 'Bis zu 15 je Gerät. Pornografie, Dating, Glücksspiel, Banken und Geräte ohne Protokoll bleiben immer hier.')}`).replace('<details', '<details class="hinten"')}${a.id == 'openrouter' ? ez('Nur Anbieter, die nichts speichern', 'OpenRouter reicht deine Fragen an andere Firmen weiter. Eingeschaltet nur an solche, die nichts aufheben, dafür stehen weniger Modelle zur Wahl. Anbieter, die mit Fragen trainieren, sind immer ausgeschlossen.', sw(!k.speicherung_erlaubt, 'kif', 'speicherung_erlaubt', 'Nur Anbieter, die nichts speichern')) : ''}${k.fragen ? ez('Selbst nachsehen', 'Zeigt wörtlich, was bei einer Frage hinausgeht. Dabei wird nichts gesendet.', '<button class="btn" data-m="kivor">Zeig mir, was gesendet wird</button>') : ''}<h2 class="zw">Andersherum</h2>` : ''}${ez('KI von außen zugreifen lassen', 'Claude und andere Programme bedienen den Server über MCP.', '<button class="btn" data-m="etab" data-w="zugang">Schlüssel anlegen</button>')}`;
}

// Listenpflege und Aufräumen, beides auf der Seite „Listen“
let PFL = null, NUTZ = null, pfText = null, pfZeit;
async function ladePf() {
  clearTimeout(pfZeit);
  if (!admin()) return;
  try { PFL = await api('GET', 'pflege'); } catch (e) { return schlecht(e.message); }
  if (seite == 'listen' && !form) alles();
  if (PFL.laeuft) pfZeit = setTimeout(ladePf, 3000);
}
const pfVorRand = () => `<div class="kd"><div><h2>Das würde gesendet</h2></div>${zu}</div><p class="m s" style="margin-bottom:12px">Gesendet wird dabei nichts. Namen von dir, Domains aus dem Heimnetz und Kennungen sind schon herausgenommen.</p>${pfText === '' ? '<p class="m">Gerade gibt es nichts zu prüfen. Jede Domain ist höchstens einmal im Monat an der Reihe.</p>' : pfText ? `<pre class="kvt" tabindex="0" aria-label="Wörtlicher Text">${esc(pfText)}</pre>` : '<p class="m">Wird zusammengestellt …</p>'}`;
const PFW = { werbung: 'Werbung', tracking: 'Tracking', schaden: 'Schadsoftware', stoert: 'Sperre stört wahrscheinlich' };

function pfVorschlag(v) {
  const f = v.art == 'freigeben', w = [PFW[v.was], `zu ${v.sicher} % sicher`, v.zweit?.length ? 'steht auch auf ' + und(v.zweit) : f ? '' : 'steht auf keiner strengen Liste', v.anfragen ? zahlw(v.anfragen, 'Anfrage', 'Anfragen') + ' in 7 Tagen' : ''];
  return ez(`<span style="overflow-wrap:anywhere">${esc(v.domain)}</span>`, `${esc(v.grund)}<br>${esc(w.filter(Boolean).join(', '))}`, `<span class="kn"><button class="btn" data-m="pfja" data-w="${esc(v.id)}">${f ? 'Freigeben' : 'Sperren'}</button><button class="btn" data-m="pfnein" data-w="${esc(v.id)}">Nein</button></span>`);
}

function pfTeil() {
  if (!admin()) return '';
  const p = PFL, folgt = S0.verbund.folgt;
  const modus = p && ez('Betriebsart', 'Von selbst gesperrt wird nur, was auch auf einer strengen, von Menschen gepflegten Liste steht. Freigaben bestätigst du immer selbst.', `<select class="feld kurz" id="pfmod" aria-label="Betriebsart der Listenpflege">${optl([['aus', 'Aus'], ['vorschlag', 'Nur vorschlagen'], ['auto', 'Eindeutiges selbst sperren']], p.modus)}</select>`);
  const letzte = p && (p.laeuft ? 'Die KI sieht gerade die Domains durch …' : p.fehler ? `<span class="wauf"><i class="p w"></i> ${esc(p.fehler)}</span>` : !zeitp(p.letzte) ? 'Noch nicht geprüft.' : p.angesehen ? `Zuletzt ${wann1(zeitp(p.letzte))}: ${zahlw(p.angesehen, 'Domain', 'Domains')} angesehen${p.auto ? `, ${p.auto} selbst gesperrt` : ''}.` : `Zuletzt ${wann1(zeitp(p.letzte))}, es gab nichts Neues.`);
  const vs = p?.vorschlaege.filter(v => v.art == 'sperren') || [], vf = p?.vorschlaege.filter(v => v.art == 'freigeben') || [];
  return `<div class="ein" id="pflege" style="padding-top:0"><h2>Von der KI pflegen lassen</h2><p class="m">Einmal am Tag sieht sie bis zu 150 Domains durch, die bei dir wirklich gefragt wurden. Sie findet Werbung und Tracker, die keine deiner Listen kennt, und Sperren, die etwas kaputt machen.</p>${!p ? '<p class="m s" style="margin-top:10px">Wird geladen …</p>' : folgt ? `<p class="m s" style="margin-top:10px">Das übernimmt der Hauptserver ${esc(folgt.adresse)}. Dieser Server meldet ihm, welche Domains hier gefragt werden.</p>` : !p.ki ? ez('Dafür fehlt noch eine KI', 'Zum Beispiel über OpenRouter, Claude oder Ollama im eigenen Netz.', '<button class="btn" data-m="pfki">KI anbinden</button>') : `${modus}${p.modus == 'auto' ? ez('Höchstens so viele am Tag selbst sperren', 'Was einen Monat lang niemand mehr fragt, fliegt von selbst wieder heraus.', `<select class="feld kurz" id="pftag" aria-label="Höchstens so viele am Tag">${optl(mitListe([5, 10, 25, 50, 100].map(x => [x, x + ' Domains']), p.je_tag, v => v + ' Domains'), p.je_tag)}</select>`) : ''}${ez('Prüfung', letzte, `<button class="btn" data-m="pfjetzt" ${p.laeuft ? 'disabled' : ''}>${p.laeuft ? 'Läuft …' : 'Jetzt prüfen'}</button>`)}<button class="lk" data-m="pfvor">Zeig mir, was gesendet wird</button>`}
${vs.length ? `<h3 class="pfh">Vorschläge zum Sperren</h3>${vs.map(pfVorschlag).join('')}` : ''}${vf.length ? `<h3 class="pfh">Vorschläge zum Freigeben</h3>${vf.map(pfVorschlag).join('')}` : ''}${p?.eintraege.length ? auf('pfe', `KI-Liste ansehen, ${zahlw(p.eintraege.length, 'Domain', 'Domains')}`, p.eintraege.map(x => ez(`<span style="overflow-wrap:anywhere">${esc(x.domain)}</span>`, `${esc(x.grund)}<br>${x.auto ? 'Selbst gesperrt' : 'Von dir bestätigt'} ${wann1(zeitp(x.seit))}`, folgt ? '' : `<button class="btn" data-m="pfweg" data-w="${esc(x.domain)}">Entfernen</button>`)).join('')) : ''}</div>
<div class="ein" style="padding-top:0"><h2>Listen aufräumen</h2><p class="m">Viele Domains machen die Antworten nicht spürbar langsamer, sie kosten vor allem Arbeitsspeicher. Listen, die nichts Eigenes beitragen, kannst du trotzdem weglassen.</p>${NUTZ ? nutzTeil() : '<button class="btn" data-m="nutz" style="margin-top:10px">Listen vergleichen</button>'}</div>`;
}
function nutzTeil() {
  const l = NUTZ.map(n => ({ ...n, l: S0.listen.find(x => x.id == n.id) })).filter(n => n.l?.an).sort((a, b) => a.allein - b.allein || a.nur - b.nur);
  const weg = n => !n.schutz && !n.allein;
  return l.map(n => ez(esc(n.l.name), `${z(n.domains)} Domains, davon ${z(n.nur)} auf keiner anderen Liste. ${n.treffer ? `In 7 Tagen ${z(n.treffer)} Treffer, ${n.allein ? z(n.allein) + ' nur durch diese Liste' : 'alle auch durch andere Listen'}.` : n.schutz ? 'In 7 Tagen kein Treffer. Bei Schutz vor Betrug ist das ein gutes Zeichen.' : 'In 7 Tagen kein Treffer.'}`, weg(n) ? `<button class="btn" data-m="nutzaus" data-w="${esc(n.id)}">Ausschalten</button>` : `<span class="an1">${I('ok')}Behalten</span>`)).join('') || '<p class="m s" style="margin-top:10px">Es ist keine Liste an.</p>';
}

const pfSetze = x => tu(async () => { await api('PUT', 'pflege', { modus: PFL.modus, je_tag: PFL.je_tag, ...x }); await ladePf(); }, 'Gespeichert');
const pfTu = (id, ja, text) => tu(async () => { await api('POST', 'pflege/vorschlaege', { ids: [id], ja }); await ladePf(); }, text);
Object.assign(MK, {
  kiauf: () => { if (!MW.laedt) { const da = MW.dienst == 'openrouter' && kiArt() == 'openrouter' && kiM.length; if (!da) kiM = []; Object.assign(MW, { dienst: da ? 'openrouter' : '', auf: !!da, fehler: '', such: '', von: '', zeig: 'tipp', wert: null }); } waehle('ki'); },
  mwjetzt: w => { const alt = S0.ki_einstellung.modell; if (w != alt) tu(() => api('PUT', 'ki', { ...S0.ki_einstellung, modell: w }), 'Modell umgestellt', () => api('PUT', 'ki', { ...S0.ki_einstellung, modell: alt })); },
  kisp: () => inForm(() => api('PUT', 'ki', kiLies(true)), 'KI angebunden'),
  mwlad: () => mwLade(),
  mwauf: () => { if (!kiM.length || MW.dienst != $('#kart').value) return mwLade(); MW.auf = !MW.auf; mwZeichne(); $(MW.auf ? '#mws' : '.mwk').focus({ preventScroll: !MW.auf }); },
  mwzeig: w => { MW.zeig = w; mwZeichne(); $(`[data-m="mwzeig"][data-w="${w}"]`).focus(); },
  mwmehr: () => { MW.n += 40; const t = $('#mwx').scrollTop; $('#mwx').innerHTML = mwListe(); $('#mwx').scrollTop = t; },
  mwnimm: w => { $('#kmod').value = w; MW.wert = { dienst: $('#kart').value, id: w }; MW.auf = false; fehler = ''; $('#seite .fehl')?.remove(); mwZeichne(); $('.mwk').focus(); },
  mwtipp: () => { $('#mw').innerHTML = `<label class="lab">Kennung des Modells<input class="feld" id="mwk" value="${esc($('#kmod').value)}" autocomplete="off" spellcheck="false"></label>`; $('#mwk').focus(); },
  async kitest(w, b) { b.disabled = true; try { const r = await api('POST', 'ki/test'); sag(`Funktioniert, Antwort nach ${geld(r.ms / 1000)} Sekunden`); } catch (e) { schlecht(e.message); } b.disabled = false; },
  kid: w => { const o = S0.ki_einstellung.ohne; tu(() => api('PUT', 'ki', { ...S0.ki_einstellung, ohne: o.includes(w) ? o.filter(x => x != w) : [...o, w] }), 'Gespeichert'); },
  pfauf: () => { geh('listen'); setTimeout(() => $('#pflege')?.scrollIntoView({ block: 'start' }), 60); },
  pfki: () => { einT = 'ki'; geh('einst'); },
  async pfjetzt() { try { await api('POST', 'pflege/jetzt'); PFL.laeuft = true; alles(); pfZeit = setTimeout(ladePf, 2000); } catch (e) { schlecht(e.message); } },
  async pfvor() { pfText = null; waehle('pfv'); try { pfText = (await api('GET', 'pflege/vorschau')).text; } catch (e) { schlecht(e.message); } if (wahl == 'pfv') rand(); },
  pfja: w => pfTu(w, true, 'Übernommen'),
  pfnein: w => pfTu(w, false, 'Wird nicht mehr vorgeschlagen'),
  pfweg: w => tu(async () => { await api('DELETE', 'pflege/' + enc(w)); await ladePf(); }, w + ' ist nicht mehr gesperrt'),
  async nutz(w, b) { b.disabled = true; try { NUTZ = await api('GET', 'listen/nutzen'); alles(); } catch (e) { schlecht(e.message); b.disabled = false; } },
  nutzaus: w => { const l = S0.listen.find(x => x.id == w); tu(async () => { await api('PUT', 'listen', { id: w, an: false }); NUTZ = await api('GET', 'listen/nutzen'); }, l.name + ' ist aus', () => api('PUT', 'listen', { id: w, an: true })); }
});
document.addEventListener('change', e => {
  if (e.target.id == 'pfmod') pfSetze({ modus: e.target.value });
  if (e.target.id == 'pftag') pfSetze({ je_tag: +e.target.value });
});
document.addEventListener('input', e => {
  if (e.target.id == 'mws') { MW.such = e.target.value; mwNurListe(); }
  if (e.target.id == 'mwk') { $('#kmod').value = e.target.value.trim(); MW.wert = { dienst: $('#kart').value, id: $('#kmod').value }; }
});
document.addEventListener('change', e => {
  if (e.target.id == 'mwv') { MW.von = e.target.value; mwNurListe(); }
  if (e.target.id == 'mwo') { MW.ord = e.target.value; mwNurListe(); }
  // Mit einem neuen Schlüssel stehen auch die Modelle bereit.
  if (e.target.id == 'kkey' && e.target.value.trim() && $('#mw') && $('#kart').value != 'openrouter') mwLade();
});
// Escape schließt nur die Liste, nicht das ganze Formular.
document.addEventListener('keydown', e => { if (e.key == 'Escape' && MW.auf && e.target.closest?.('#mw')) { e.stopPropagation(); e.preventDefault(); MW.auf = false; mwZeichne(); $('.mwk').focus(); } }, true);