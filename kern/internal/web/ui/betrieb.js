'use strict';
// Betrieb: die Seite „Server“ mit beiden Servern und der gemeinsamen Adresse,
// die Hilfe „Seite geht nicht“ und der Verlauf der Änderungen. Wird zwischen
// kinder.js und mehr.js geladen, Bausteine aus mehr.js stehen deshalb nur
// innerhalb von Funktionen.

// Zwei Server
let HA = null, haWeg = 0, haLaed = false, haP = null, haSchl = '';
const HF = { weg: 'haupt', f: '', lauf: '' }; // Eingaben und Fehler überstehen das Neuzeichnen
const haStand = s => haWeg ? ['g', 'Zuletzt: ' + haWort(s)[1]] : haWort(s);
const haWort = s => !s.erreichbar ? ['b', 'Nicht erreichbar'] : { gesund: ['', 'Läuft'], begrenzt: ['w', 'Läuft eingeschränkt'], stumm: ['b', 'Beantwortet keine Anfragen'] }[s.dns] || ['g', 'Zustand unbekannt'];
const haHaupt = () => HA.server.find(s => s.rolle == 'haupt'), haAnderer = () => HA.server.find(s => !s.hier), haIch = () => HA.server.find(s => s.hier), haNeben = () => haIch().rolle == 'neben';
const haLink = s => /^https?:\/\//.test(s.oberflaeche) ? `<a class="lk" href="${esc(s.oberflaeche)}" target="_blank" rel="noopener">Oberfläche öffnen</a>` : '';
// Seit wann, gemessen an der Uhr des Servers
const haVor = d => { const s = (new Date(HA.jetzt) - d) / 1e3; return s < 30 ? 'gerade eben' : s < 60 ? 'vor einer halben Minute' : wann1(d); };
// Ist alles vom Hauptserver beim Nebenserver angekommen? [Punkt, Überschrift, Erklärung]
const haSync = () => {
  const n = haNeben(), a = n ? HA.abgleich : HA.server.find(s => s.rolle == 'neben' && zeitp(s.zuletzt)); if (!a) return null;
  const da = zeitp(a.zuletzt), seit = zeitp(a.gleich_seit), wer = n ? 'Dieser Server' : esc(a.name), alt = !da || new Date(HA.jetzt) - da > 2e4, zul = da ? ` Zuletzt geklappt hat es ${haVor(da)}.` : '';
  if (HF.sync) return ['g', 'Überträgt alles noch einmal …', 'Das dauert höchstens ein paar Sekunden.'];
  if (a.abgelehnt) return ['b', 'Nicht übernommen', `${wer} meldet: ${esc(a.abgelehnt)}`];
  if (n && a.fehler) return ['b', 'Abgleich klappt gerade nicht', esc(a.fehler) + zul];
  if (alt) return ['b', 'Abgleich klappt gerade nicht', wer + ' meldet sich nicht.' + zul];
  if (a.gleich === undefined) return ['', 'Server sind verbunden', 'Zuletzt abgeglichen ' + haVor(da) + '.'];
  if (!a.gleich) return ['w', 'Eine Änderung ist unterwegs', wer + ' übernimmt sie in wenigen Sekunden.'];
  return ['', 'Alles übertragen', `Listen, Regeln, Geräte und Gruppen sind auf beiden Servern gleich.${!seit || haVor(seit) == haVor(da) ? ' Geprüft ' + haVor(da) + '.' : ' Letzte Übertragung ' + haVor(seit) + ', geprüft ' + haVor(da) + '.'}`];
};
const haZeile = s => {
  const [p, w] = haStand(s), g = HA.gemeinsam.einstellungen, seit = zeitp(s.seit), zl = zeitp(s.zuletzt);
  const trenn = g.an || s.hier ? '' : s.rolle == 'neben' ? `<button class="lk rot" data-m="nebenweg" data-w="${esc(s.id)}" data-sicher="Wirklich trennen?">Trennen</button>` : s.rolle == 'haupt' ? '<button class="lk rot" data-m="trennen" data-sicher="Wirklich trennen?">Trennen</button>' : '';
  return `<li class="hz"><div class="hzn"><span class="sy">${I('server')}</span><div><b>${esc(s.name)}</b><small>${{ haupt: 'Hauptserver', neben: 'Nebenserver' }[s.rolle] || 'Einziger Server'}${s.hier && s.rolle ? ', hier bist du gerade' : ''}</small></div></div>
<div><span class="hst ${p || 'o'}"><i class="p ${p}"></i>${w}</span></div>
${[['Adresse', esc(s.adresse)], ['Heute', zahlw(s.anfragen, 'Anfrage', 'Anfragen') + `<small>${z(s.blockiert)} blockiert</small>`], s.erreichbar ? ['Gestartet', seit ? wann1(seit) : ''] : ['Zuletzt da', zl ? wann1(zl) : 'noch nie']].map(x => `<div class="num"><small>${x[0]}</small>${x[1]}</div>`).join('')}
<div class="hkn">${s.hier ? '' : haLink(s) + trenn}</div></li>`;
};
// Einspringen und Zurückgeben gehören zusammen und stehen in einer Zeile.
const haWechsel = () => {
  const h = haHaupt()?.name, aus = []; let zurueck = null;
  for (const w of HA.wechsel) {
    if (w.name == h) { if (zurueck) aus.push([zurueck]); zurueck = w; } else { aus.push([w, zurueck]); zurueck = null; }
  }
  if (zurueck) aus.push([zurueck]);
  const dauer = (a, b) => { const s = Math.max(1, Math.round((new Date(b.zeit) - new Date(a.zeit)) / 1e3)); return s < 60 ? zahlw(s, 'Sekunde', 'Sekunden') : zahlw(Math.round(s / 60), 'Minute', 'Minuten'); };
  const l = aus.map(([w, b]) => `<li><span class="m num s">${wann1(new Date(w.zeit))}</span><span><b>${esc(w.name)}</b> ${w.name == h ? 'hat übernommen' : b ? 'ist ' + dauer(w, b) + ' lang eingesprungen' : 'ist eingesprungen'}<small>${esc(w.grund)}</small></span></li>`);
  return !l.length ? '<p class="m">Bisher keiner. Hier steht künftig, wann welcher Server übernommen hat und warum.</p>'
    : `<ol class="hw">${l.slice(0, 3).join('')}</ol>${l.length > 3 ? `<details data-kauf="hawx" ${kOffen.has('hawx') ? 'open' : ''}><summary>${l.length - 3} ältere zeigen</summary><ol class="hw">${l.slice(3).join('')}</ol></details>` : ''}`;
};
const haLive = () => {
  if (!HA) return `<p class="m rahmen">${haWeg ? 'Der Server antwortet gerade nicht. Diese Seite versucht es weiter.' : 'Wird geladen …'}</p>`;
  const g = HA.gemeinsam, e = g.einstellungen, an = haAnderer(), schlecht = HA.server.filter(s => haWort(s)[0]), lang = haWeg && Date.now() - haWeg > 3e4, sy = HA.gekoppelt && haSync();
  const kopf = haWeg ? ['g', lang ? 'Seit ' + Math.round((Date.now() - haWeg) / 1e3) + ' Sekunden keine Antwort' : 'Gerade antwortet niemand', lang ? 'So lange dauert ein Wechsel normalerweise nicht. Öffne die Oberfläche des anderen Servers über dessen eigene Adresse.' : 'Beim Umschalten ist das für ein paar Sekunden normal. Die Seite lädt von selbst weiter.']
    : schlecht.length ? [haWort(schlecht[0])[0], esc(schlecht[0].name) + ': ' + haWort(schlecht[0])[1], HA.gekoppelt && schlecht.length < HA.server.length ? 'Der andere Server arbeitet weiter.' : S0.gestoert ? 'Das eigene Auflösen ist gestört. Mehr dazu unter „Auflösung“.' : '']
    : HA.gekoppelt ? ['', HA.server.length == 2 ? 'Beide Server laufen' : 'Alle Server laufen', e.an ? 'Fällt einer aus, springt der andere von selbst ein.' : 'Für das Umschalten von selbst fehlt noch die gemeinsame Adresse.']
    : ['', 'Dein Server läuft', 'Fällt er aus, finden deine Geräte keine Seiten mehr. Ein zweiter Server fängt das ab.'];
  const stufe = { aus: 'g', fehler: 'b', start: 'w', wartet: 'w' }[g.stufe] ?? '', haelt = HA.server.find(s => s.haelt);
  const zeile = (sym, p, t, x, r = '') => `<div class="hlz">${FT(sym, p == 'b' ? 'var(--bad)' : 'var(--c1)')}<div><b><i class="p ${haWeg ? 'g' : p}"></i>${t}</b><p class="m s">${x}</p></div>${r}</div>`;
  const wartung = g.haelt && an?.erreichbar && !haWeg ? `<button class="btn" data-m="haueb" data-sicher="Jetzt umschalten?"${haIch().rolle == 'haupt' ? ' title="Für Wartung. Nach dem Neustart des Hauptservers, spätestens nach 15 Minuten, kommt die Adresse zurück."' : ''}>${haIch().rolle == 'haupt' ? 'An ' + esc(an.name) + ' übergeben' : 'An den Hauptserver zurückgeben'}</button>` : !g.haelt && an?.haelt && an.erreichbar ? `<span class="m s">Übergeben kannst du auf ${esc(an.name)}.</span>` : '';
  return `<section class="ein hueb"><h2 class="hgr"><i class="p ${kopf[0]}"></i>${kopf[1]}</h2><p class="m">${kopf[2]}</p>
${sy ? zeile('abgl', ...sy, HA.abgleich.gleich === undefined && haNeben() || !haNeben() && HA.server.every(s => s.gleich === undefined) ? '' : `<button class="btn h" data-m="hasync" ${HF.sync || haWeg ? 'disabled' : ''}>${HF.sync ? 'Überträgt …' : 'Jetzt abgleichen'}</button>`) : ''}
${HA.gekoppelt && e.an ? zeile('netz', stufe, `Gemeinsame Adresse <span class="num">${esc([e.adresse, e.adresse6].filter(Boolean).join(' und '))}</span>`, (haelt && !stufe ? `Anfragen dorthin beantwortet gerade <strong>${esc(haelt.name)}</strong>.` : esc(g.text)) + (g.hinweise || []).map(h => `<br>${esc(h)}`).join(''), wartung) : ''}</section>
<section class="ein hsv ${haWeg ? 'alt' : ''}"><ul>${[...HA.server].sort((a, b) => (b.rolle == 'haupt') - (a.rolle == 'haupt')).map(haZeile).join('')}</ul></section>
${e.an || HA.wechsel.length ? `<section class="ein"><h2>Letzte Wechsel</h2>${haWechsel()}</section>` : ''}`;
};
const hfFeld = (k, t, ph, a = '', vor = '') => `<label class="lab">${t}<input class="feld" id="hf_${k}" data-hf="${k}" value="${esc(HF[k] ?? vor ?? '')}" placeholder="${esc(ph)}" autocomplete="off" spellcheck="false" ${a}></label>`;
const haFehl = () => HF.f ? `<p class="fehl" role="alert" style="margin-top:12px">${esc(HF.f)}</p>` : '';
const haPruefung = p => {
  const name = esc(p.name || 'dem anderen Server'), nein = t => `<button class="btn rot" data-m="haweg" data-w="${esc(p.id)}">${t}</button>`;
  if (p.gescheitert) return `<p class="hold">${esc(p.hinweis || 'Die Kopplung hat nicht geklappt.')}</p>${nein('Neu beginnen')}`;
  if (!p.fingerabdruck) return `${neuCode ? kopBox(neuCode, 'Kopplungscode') : ''}<p>Kopiere den Code. Öffne den zweiten Server und füge ihn dort ein: bei der Einrichtung oder auf der Seite „Server“ unter „Er kommt zu einem anderen dazu“. Komm danach hierher zurück.</p><p class="m s" style="margin-top:8px">Hier geht es von selbst weiter. Der Code gilt einmal, bis ${uhr(new Date(p.bis))} Uhr.</p><p style="margin-top:10px">${nein('Code verwerfen')}</p>`;
  const zahl = `<div class="hfin num" aria-label="Fingerabdruck">${esc(p.fingerabdruck)}</div>`;
  if (p.bestaetigt && p.haupt) return `<p>Bestätigt. Der zweite Server holt sich jetzt die Einstellungen, das dauert ein paar Sekunden.</p>`;
  if (p.bestaetigt) return `<p>Fertig, hier ist nichts mehr zu tun. Geh zurück zum ersten Server und vergleiche dort diese Zahl:</p>${zahl}<p class="m s">Sobald du sie dort bestätigst, holt sich dieser Server alles von selbst.</p>`;
  if (p.haupt) return `<p>${p.name ? `<b>${name}</b>` : 'Ein Server'}${p.adresse ? ` <span class="num">(${esc(p.adresse)})</span>` : ''} möchte dazukommen. Zeigt der zweite Server dieselbe Zahl?</p>${zahl}<div class="hknopf"><button class="btn h" data-m="haja" data-w="${esc(p.id)}">Ja, dieselbe Zahl</button>${nein('Nein, abbrechen')}</div>`;
  return `<p>Öffne ${name}${p.adresse ? ` <span class="m num">(${esc(p.adresse)})</span>` : ''} daneben. Auf beiden Servern muss dieselbe Zahl stehen. Dieser hier zeigt:</p>${zahl}<div class="zweier ein1">${hfFeld('finger', 'Tippe die Zahl vom anderen Server ein', p.fingerabdruck.replace(/\d/g, '0'), 'inputmode="numeric" data-enter')}<button class="btn h" data-m="hafin" data-w="${esc(p.id)}">Bestätigen</button></div><p class="m s" style="margin-top:10px">Steht dort eine andere Zahl, sitzt jemand dazwischen. Dann brich ab.</p><p style="margin-top:10px">${nein('Stimmt nicht, abbrechen')}</p>`;
};
const haSchritte = () => !haP ? '' : `<ol class="hp">${haP.schritte.map(s => { const [i, w, p] = { gut: ['ok', 'In Ordnung', 'gut'], offen: ['clock', 'Noch offen', 'offen'], warnung: ['bell', 'Achtung', 'warn'], fehler: ['x', 'Fehlt', 'fehl2'] }[s.stand] || ['clock', 'Noch offen', 'offen']; return `<li class="${p}">${I(i)}<div><b>${esc(s.titel)}</b> <span class="hpw">${w}</span><p class="m s">${esc(s.text)}</p>${s.hilfe ? `<p class="s">${esc(s.hilfe)}</p>` : ''}</div></li>`; }).join('')}</ol>`;
const haWerte = () => { const e = HA.gemeinsam.einstellungen, w = (k, a) => ((haNeben() && k != 'schnitt' ? null : HF[k]) ?? a ?? '').trim(); return { ...e, partner: haAnderer()?.id || e.partner, adresse: w('adresse', e.adresse), adresse6: w('adresse6', e.adresse6), schnittstelle: w('schnitt', e.schnittstelle) }; };
const haEin = () => {
  if (!HA) return '';
  const e = HA.gemeinsam.einstellungen, pr = HA.pruefungen || [], offen = pr[0], schritt = HA.gekoppelt ? e.an ? 4 : 3 : offen?.fingerabdruck || offen?.gescheitert ? 2 : 1;
  const S1 = ['Code am zweiten Server einfügen', 'Zahl vergleichen', 'Gemeinsame Adresse einschalten', 'Im Router eintragen'];
  if (HA.gekoppelt && haNeben() && !e.an) return `<div class="ein"><h2>Hier ist alles fertig</h2><p class="m">Die gemeinsame Adresse stellst du am ersten Server ein. Dieser hier übernimmt sie von selbst.</p>${haAnderer() ? haLink(haAnderer()) : ''}</div>`;
  const auf = [
    () => offen ? haPruefung(offen) : `<div class="ch" role="group" aria-label="Rolle dieses Servers"><button data-m="harolle" data-w="haupt" aria-pressed="${HF.weg == 'haupt'}">Dieser Server ist der erste</button><button data-m="harolle" data-w="neben" aria-pressed="${HF.weg == 'neben'}">Er kommt zu einem anderen dazu</button></div>${HF.weg == 'haupt'
      ? `<p class="m" style="margin-top:12px">Zeronado muss auf dem zweiten Gerät schon laufen. Listen, Regeln, Geräte und Gruppen kommen dann von hier.</p>${HA.moeglich === false ? '' : `<div class="zweier ein1">${hfFeld('wunsch', 'Gemeinsame Adresse für beide Server', '192.168.1.3', 'inputmode="decimal" data-enter')}<span></span></div><p class="m s" style="margin-top:6px">Eine freie Adresse, die der Router nicht selbst vergibt. Du kannst sie auch später festlegen.</p>`}<details data-kauf="havadr" ${kOffen.has('havadr') || !HF.vadr ? 'open' : ''}><summary>Adresse dieses Servers</summary><div class="zweier" style="max-width:520px">${hfFeld('vadr', 'So erreicht ihn der zweite Server', '192.168.1.2:8080', 'data-enter')}</div></details><div class="hknopf"><button class="btn h" data-m="vcode" ${HF.lauf ? 'disabled' : ''}>${HF.lauf == 'code' ? 'Prüft die Adresse …' : 'Code erzeugen'}</button></div>${S0.verbund.neben.filter(x => !zeitp(x.zuletzt)).map(x => ez('Code noch nicht eingelöst', 'Erzeugt ' + wann1(new Date(x.angelegt)), `<button class="btn" data-m="nebenweg" data-w="${esc(x.id)}">Verwerfen</button>`)).join('')}`
      : `<p class="m" style="margin-top:12px">Den Code bekommst du am ersten Server auf der Seite „Server“. Listen, Regeln, Geräte und Gruppen von dort ersetzen die von hier. Benutzer und KI bleiben getrennt.</p><div class="zweier ein1">${hfFeld('code', 'Kopplungscode vom ersten Server', '', 'data-enter')}<button class="btn h" data-m="beitritt" data-sicher="Einstellungen hier ersetzen?">Anschließen</button></div>`}`,
    () => haPruefung(offen),
    () => haAdresse(),
    () => `<p>Trage im Router <b class="num">${esc(e.adresse)}</b> als einzigen DNS-Server ein. Dann merken deine Geräte nichts davon, wenn ein Server ausfällt.</p>${kopBox(e.adresse, 'Gemeinsame Adresse')}`
  ];
  if (schritt == 4) return `<div class="ein" style="padding-top:0"><h2>Im Router eintragen</h2>${auf[3]()}</div><div class="ein" style="padding-top:0"><h2>Gemeinsame Adresse einstellen</h2>${haAdresse()}</div>${HA.pruefungen?.length ? `<div class="ein" style="padding-top:0"><h2>Neue Kopplung</h2>${haPruefung(offen)}${haFehl()}</div>` : ''}`;
  return `<div class="ein"><h2>${HA.gekoppelt ? 'Noch zwei Schritte' : 'Zweiten Server einrichten'}</h2><p class="m">Beide Server teilen sich eine zusätzliche Adresse. Fällt einer aus, übernimmt der andere sie nach wenigen Sekunden.</p><ol class="hs">${S1.map((t, i) => `<li class="${i + 1 < schritt ? 'da' : i + 1 == schritt ? 'jetzt' : ''}" ${i + 1 == schritt ? 'aria-current="step"' : ''}><span class="hnr">${i + 1 < schritt ? I('ok') : i + 1}</span><div><b>${t}</b>${i + 1 < schritt ? '<span class="vh"> erledigt</span>' : ''}${i + 1 == schritt ? `<div class="hauf">${auf[i]()}${haFehl()}</div>` : ''}</div></li>`).join('')}</ol></div>`;
};
const haAdresse = () => {
  const e = HA.gemeinsam.einstellungen, neben = haNeben(), an = haAnderer(), w = haWerte(), geprueft = haP && haP.fuer == JSON.stringify(w), schlimm = haP?.schritte.some(s => s.stand == 'fehler'), lauf = HF.lauf;
  if (HA.moeglich === false) return '<p class="hold">Die gemeinsame Adresse gibt es nur, wenn Zeronado auf Linux läuft. Ohne sie trägst du im Router beide Server als DNS-Server ein.</p>';
  const pruef = `<button class="btn ${geprueft && !schlimm || e.an ? '' : 'h'}" data-m="hapr" ${lauf ? 'disabled' : ''}>${lauf == 'pr' ? 'Prüft …' : haP ? 'Noch einmal prüfen' : e.an || neben ? 'Diesen Server prüfen' : 'Prüfen'}</button>`;
  const anschluss = `<details data-kauf="hamehr" ${kOffen.has('hamehr') ? 'open' : ''}><summary>Weitere Angaben</summary><div class="zweier" style="max-width:520px">${neben ? '' : hfFeld('adresse6', 'IPv6-Adresse, freiwillig', 'fd00::53', '', e.adresse6)}${hfFeld('schnitt', 'Netzwerkanschluss, leer: automatisch', 'eth0', '', e.schnittstelle)}</div></details>`;
  if (neben) return `<p>${e.an ? 'Eingeschaltet mit <b class="num">' + esc(e.adresse) + '</b>.' : 'Noch nicht eingeschaltet.'} Einstellen kannst du sie am Hauptserver ${esc(an?.name)}.</p>${an ? haLink(an) : ''}${anschluss}<div class="hknopf">${pruef}${w.schnittstelle != e.schnittstelle ? `<button class="btn h" data-m="haset" data-w="${e.an ? 1 : ''}">Anschluss speichern</button>` : ''}</div>${haSchritte()}`;
  const neu = JSON.stringify(w) != JSON.stringify({ ...e, partner: w.partner });
  return `${e.an ? '' : '<p class="m">Nimm eine freie Adresse aus deinem Netz, die der Router nicht selbst vergibt.</p>'}<div class="zweier ein1">${hfFeld('adresse', 'Gemeinsame Adresse', '192.168.1.3', 'inputmode="decimal" data-enter', e.adresse)}<span></span></div>${anschluss}<div class="hknopf">${pruef}${!e.an || neu ? `<button class="btn ${geprueft && !schlimm ? 'h' : ''}" data-m="haset" data-w="1" ${!geprueft || schlimm || lauf ? 'disabled' : ''}>${lauf == 'set' ? 'Schaltet ein …' : e.an ? 'Änderung übernehmen' : 'Einschalten'}</button>` : ''}${e.an ? '<button class="btn rot" data-m="haset" data-w="" data-sicher="Wirklich ausschalten?">Ausschalten</button>' : ''}</div>${haSchritte()}${e.an ? '<p class="m s" style="margin-top:12px">Zum Trennen der Server schalte zuerst die gemeinsame Adresse aus.</p>' : ''}`;
};

function haZeig(immer) {
  const l = $('#halive'), n = $('#haein'); if (seite != 'server' || !l || $('#haupt .frage') && !immer) return;
  const neu = haLive(), f = fokus(); if (l._t != neu) { l.innerHTML = neu; l._t = neu; }
  // Der Teil mit Eingaben wird nur neu gezeichnet, wenn sich dort etwas ändert.
  const k = haKenn();
  if (k != haSchl && (immer || !n.contains(document.activeElement) || !document.activeElement.matches('input'))) { n.innerHTML = haEin(); haSchl = k; }
  if (f && !$(f)?.contains(document.activeElement)) $(f)?.focus({ preventScroll: true });
}
const haKenn = () => JSON.stringify([HA?.gekoppelt, HA?.gemeinsam.einstellungen, HA?.pruefungen, HA?.server.map(s => [s.id, s.name, s.rolle]), HF.f, HF.lauf, HF.weg, neuCode, haP, S0?.verbund.neben.length]);
async function haHolen() {
  if (seite != 'server' || document.hidden || !S0 || haLaed) return;
  haLaed = true;
  try {
    const h = await api('GET', 'ha', undefined, 5000), wieder = haWeg; HA = h; haWeg = 0;
    if (wieder) { await lade(); nav(); }
    haWunsch();
  } catch {
    // Nach einem Wechsel antwortet der andere Server. Er hat eigene Anmeldungen.
    if (!S0) { haLaed = false; if (haWeg) sag('Jetzt antwortet der andere Server. Melde dich dort an.'); return; }
    haWeg ||= Date.now();
  }
  haLaed = false; haZeig();
}
// Die gewünschte Adresse geht nach dem Koppeln von selbst an, auch wenn die
// Seite dazwischen neu geladen wurde.
const WUNSCH = 'haWunsch';
function haWunsch() {
  const w = sessionStorage.getItem(WUNSCH); if (!w || !HA.gekoppelt || HF.lauf || !haNeben() && !haAnderer()?.erreichbar) return;
  sessionStorage.removeItem(WUNSCH); if (haNeben() || HA.gemeinsam.einstellungen.an) return;
  HF.adresse = w; setTimeout(() => BM.haset('1'), 0);
}
function haOeffne() { haP = null; HF.f = ''; HF.vadr ??= /^(localhost|127\.)/.test(location.hostname) ? '' : location.hostname + ':' + (location.port || (location.protocol == 'https:' ? 443 : 80)); haHolen(); }
setInterval(haHolen, 2000);
async function haTu(f, text, lauf = 'x') {
  if (HF.lauf) return; HF.f = ''; HF.lauf = lauf; haZeig(true); let gut = true;
  try { await f(); } catch (e) { gut = false; HF.f = e.message; }
  HF.lauf = ''; await haHolen(); if (!S0) return; await lade().catch(() => { }); nav(); haZeig(true); if (gut && text) sag(text);
}

// Seite geht nicht: ein Gerät für ein paar Minuten an den Blocklisten vorbei
let PR = null, prWahl = new Set(), prAlle = false;
const probeRand = () => {
  const id = wahl.slice(2), d = ger(id), kopf = `<div class="kd">${FT(d?.sy || 'kaefer', d ? gfarbe(d) : 'var(--c1)')}<div><h2>Seite geht nicht</h2><span class="m">${d ? esc(d.name) : 'Finde heraus, ob der Blocker schuld ist'}</span></div>${zu}</div>`;
  if (!d) return `${kopf}<h3 style="margin-bottom:6px">Auf welchem Gerät?</h3>${[...D].sort((a, b) => b.n - a.n).map(x => `<button class="rz" data-m="probe" data-w="${esc(x.id)}" style="grid-template-columns:minmax(0,1fr)"><span class="nm">${FI(x.sy, gfarbe(x))}<span class="cut">${esc(x.name)}</span></span></button>`).join('')}`;
  if (!PR) return kopf + '<p class="m">Wird geladen …</p>';
  const sf = sfTeil(d, admin() || !d.neu), f = PR.funde || [], war = zeitp(PR.beginn), start = t => `<button class="btn h" data-m="prstart" data-w="5" style="width:100%">${t}</button>`, ohneName = !!d.neu, alle = ohneName || prAlle, darf = admin() || !ohneName;
  if (!PR.laeuft && !war) return `${kopf}${sf}<ol class="schritte"><li>Tippe unten auf „5 Minuten ausprobieren“. So lange gelten auf diesem Gerät keine Blocklisten.</li><li>Lade die Seite auf dem Gerät neu.</li><li>Geht sie jetzt, siehst du hier, was sonst blockiert war, und kannst es freigeben.</li></ol><p class="m s" style="margin-bottom:16px">Deine eigenen Regeln, Zeitgrenzen und Sperren gelten weiter.</p>${start('5 Minuten ausprobieren')}`;
  const liste = f.length ? `<div class="ab"><h3>${PR.laeuft ? 'Bisher durchgelassen' : 'Das wäre blockiert gewesen'}</h3><p class="m s" style="margin-bottom:8px">Gib nur frei, was zur Seite passt. Werbung und Tracker kannst du blockiert lassen.</p>${f.map(x => `<button class="prf" role="checkbox" data-m="prw" data-w="${esc(x.domain)}" aria-checked="${prWahl.has(x.domain)}"><span class="haken">${I('ok')}</span><span><b>${esc(x.domain)}</b><small>${esc([(x.grund || '').replace(/^Liste: /, ''), x.kategorie].filter(Boolean).join(', '))}</small></span></button>`).join('')}</div>` : '';
  return `${kopf}${PR.laeuft ? '' : sf}${PR.laeuft ? `<div class="satz2"><b>Läuft bis ${uhr(new Date(PR.bis))} Uhr</b><p>Lade jetzt die Seite auf dem Gerät neu.</p></div>` : f.length ? '<p style="margin-bottom:16px">Ging die Seite in dieser Zeit? Dann lag es an einer dieser Domains.</p>' : '<p class="hold">Es wäre nichts blockiert gewesen. An den Blocklisten liegt es also nicht. Sieh nach, ob eine eigene Regel oder eine Zeitgrenze greift.</p>'}${liste || (PR.laeuft ? '<p class="m" style="margin-bottom:16px">Noch hat das Gerät nichts gefragt, was sonst blockiert wäre.</p>' : '')}
${f.length ? `${admin() ? `<div class="ez" style="border:0;padding-top:0"><div><b>Für alle Geräte freigeben</b>${ohneName ? '<div class="m s">Dieses Gerät hat noch keinen Namen, deshalb geht es nur für alle.</div>' : ''}</div><button class="sw" role="switch" aria-checked="${alle}" aria-label="Für alle Geräte freigeben" data-m="pralle" ${ohneName ? 'disabled' : ''}></button></div>` : ohneName ? '<p class="hold">Dieses Gerät hat noch keinen Namen. Ein Admin muss es zuerst benennen.</p>' : ''}<button class="btn h" data-m="prfrei" style="width:100%;margin-bottom:9px" ${prWahl.size && darf ? '' : 'disabled'}>${prWahl.size ? (prWahl.size == 1 ? 'Diese Domain' : prWahl.size + ' Domains') + ' freigeben' : 'Wähle aus, was frei sein soll'}</button>` : ''}
${PR.laeuft ? '<button class="btn" data-m="prstart" data-w="0" style="width:100%">Jetzt beenden</button>' : `<button class="btn" data-m="prstart" data-w="5" style="width:100%">Noch einmal 5 Minuten ausprobieren</button>`}`;
};
async function prHole() {
  const w = wahl; if (!w?.startsWith?.('p:') || w.length < 3) return;
  try { const r = await api('GET', 'probe/' + enc(w.slice(2))); if (wahl == w) { PR = r; kNeuZeichnen(); } } catch (e) { if (S0 && wahl == w && !PR) { schliesse(); schlecht(e.message); } }
}
setInterval(() => { if (S0 && !document.hidden && PR?.laeuft) prHole(); }, 2000);

// Verlauf der Änderungen
let VL = null;
async function ladeVerlauf() { try { VL = await api('GET', 'verlauf') || []; } catch (e) { if (S0) schlecht(e.message); return; } if (seite == 'einst' && einT == 'verlauf') alles(); }
const verlaufTeil = () => `<p class="m">Jede Änderung an den Einstellungen steht hier. „Zurückholen“ stellt den Stand direkt vor dieser Änderung wieder her. Alles, was danach geändert wurde, ist dann auch weg. Das Zurückholen steht selbst wieder hier, du kannst es also rückgängig machen.</p>${!VL ? '<p class="m" style="margin-top:12px">Wird geladen …</p>' : VL.map(x => ez(esc(x.was), `${esc(x.wer || 'Der Server')}, ${wann1(new Date(x.zeit))}`, `<button class="btn" data-m="vlz" data-w="${esc(x.id)}" data-sicher="Stand davor holen?">Zurückholen</button>`)).join('') || '<p class="m" style="margin-top:12px">Noch keine Änderung.</p>'}`;

const BM = {
  nmehr: () => { navAuf = !navAuf; nav(); $(navAuf ? '#nrest .ni' : '.nmehr')?.focus(); },
  harolle: w => { HF.weg = w; HF.f = ''; haZeig(true); },
  vcode: () => haTu(async () => {
    const w = (HF.wunsch || '').trim(); sessionStorage.removeItem(WUNSCH);
    if (w) {
      const f = (await api('POST', 'ha/pruefen', { einstellungen: { ...HA.gemeinsam.einstellungen, adresse: w } })).schritte.find(x => x.stand == 'fehler' && x.id != 'kopplung');
      if (f) throw new Error(f.titel + ': ' + f.text);
    }
    try { neuCode = (await api('POST', 'verbund/code', { adresse: HF.vadr || '' })).code; } catch (e) { kOffen.add('havadr'); throw e; }
    if (w) sessionStorage.setItem(WUNSCH, w);
  }, 'Code erzeugt', 'code'),
  haja: w => haTu(async () => { await api('POST', 'verbund/pruefung/' + enc(w), { fingerabdruck: HA.pruefungen.find(p => p.id == w)?.fingerabdruck || '' }); neuCode = ''; }, 'Bestätigt, die Server verbinden sich'),
  beitritt: () => haTu(async () => { await api('POST', 'verbund/beitreten', { code: (HF.code || '').trim() }); HF.code = ''; }, 'Der Code ist angenommen'),
  hafin: w => haTu(async () => { await api('POST', 'verbund/pruefung/' + enc(w), { fingerabdruck: HF.finger || '' }); HF.finger = ''; neuCode = ''; }, 'Hier bestätigt'),
  haweg: w => haTu(async () => { await api('DELETE', 'verbund/pruefung/' + enc(w)); HF.finger = ''; neuCode = ''; }, 'Kopplung verworfen'),
  hapr: () => haTu(async () => { const e = haWerte(); haP = { ...await api('POST', 'ha/pruefen', { einstellungen: e }), fuer: JSON.stringify(e) }; }, '', 'pr'),
  haset: w => haTu(async () => { await api('PUT', 'ha', { einstellungen: { ...(w || haNeben() ? haWerte() : HA.gemeinsam.einstellungen), an: !!w } }); haP = null; delete HF.adresse; delete HF.adresse6; delete HF.schnitt; }, w ? 'Die gemeinsame Adresse ist gespeichert' : 'Die gemeinsame Adresse ist ausgeschaltet', 'set'),
  hasync: async () => {
    if (HF.sync) return; HF.sync = true; haZeig(true); let f = '';
    try {
      await api('POST', 'verbund/erneut', undefined, 25000);
      // Der Nebenserver bestätigt erst bei seiner übernächsten Anfrage.
      for (let i = 0; ; i++) {
        HA = await api('GET', 'ha', undefined, 5000);
        const l = haNeben() ? [HA.abgleich] : HA.server.filter(s => s.rolle == 'neben' && zeitp(s.zuletzt));
        f = l.find(x => x.abgelehnt)?.abgelehnt || ''; if (f || l.every(x => x.gleich)) break;
        if (i > 24) { f = 'Der Nebenserver hat noch nicht bestätigt.'; break; }
        await new Promise(r => setTimeout(r, 1000));
      }
    } catch (e) { f = e.message; }
    HF.sync = false; if (!S0) return; haZeig(true); f ? schlecht('Nicht alles übertragen: ' + f) : sag('Alles übertragen');
  },
  haueb: async () => {
    const an = haAnderer().name; sag('Übergibt an ' + an + ' …');
    // Über die gemeinsame Adresse kann schon die Antwort verloren gehen, das ist kein Fehler.
    try { await api('POST', 'ha/uebergeben', undefined, 12000); } catch (e) { if (S0 && !/nicht erreichbar/.test(e.message)) schlecht(e.message); }
    haHolen();
  },
  probe: w => { PR = null; prWahl = new Set(); prAlle = false; if (!w && D.length == 1) w = D[0].id; waehle('p:' + w); prHole(); SF = null; if (w) sfHole(w); },
  prstart: async w => { const id = wahl.slice(2); try { await api('POST', 'probe/' + enc(id), { minuten: +w }); if (+w) prWahl = new Set(); } catch (e) { schlecht(e.message); } prHole(); },
  prw: w => { prWahl.has(w) ? prWahl.delete(w) : prWahl.add(w); kNeuZeichnen(); },
  pralle: () => { prAlle = !prAlle; kNeuZeichnen(); },
  prfrei: () => { const d = ger(wahl.slice(2)), alle = !!d.neu || prAlle, l = [...prWahl]; tu(async () => { await api('POST', `probe/${enc(d.id)}/frei`, { domains: l, alle }); PR = null; prWahl = new Set(); schliesse(); }, `${l.length == 1 ? l[0] : l.length + ' Domains'} für ${alle ? 'alle Geräte' : d.name} freigegeben. Du findest das unter „Regeln“.`); },
  vlz: w => tu(async () => { const r = await api('POST', 'verlauf/' + enc(w)); await ladeVerlauf(); if (r?.dhcp_aus) setTimeout(() => sag('Zurückgeholt. Der DHCP-Server blieb zur Sicherheit aus, schalte ihn unter „Netzwerk“ ein.'), 50); }, 'Der frühere Stand gilt wieder')
};
document.addEventListener('input', e => { const k = e.target.dataset?.hf; if (!k) return; HF[k] = e.target.value; if (haP && ['adresse', 'adresse6', 'schnitt'].includes(k)) { haP = null; $('.hp')?.remove(); $$('[data-m="haset"].h').forEach(b => b.disabled = true); } });
document.addEventListener('keydown', e => { if (e.key == 'Enter' && e.target.matches?.('[data-enter]')) e.target.closest('.hauf,.ein').querySelector('.btn.h:not([disabled])')?.click(); });
