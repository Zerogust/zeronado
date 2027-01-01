'use strict';
// IPv6, automatische Sicherung, Umzug von anderen Blockern, Zugang von
// unterwegs und Webfilter. Bausteine aus mehr.js nur innerhalb von Funktionen.
let I6 = null, AU = null, UW = null, WF = null, IMP = null, sichK = false, uwBild = null;
const xz = {};
Object.assign(XQ, { ipv6: () => I6, autosicherung: () => AU, unterwegs: () => UW, webfilter: () => WF });
Object.assign(XL, { ipv6: () => xholt('ipv6', x => I6 = x), autosicherung: () => xholt('autosicherung', x => AU = x), unterwegs: () => xholt('unterwegs', x => UW = x), webfilter: () => xholt('webfilter', x => WF = x) });
// Holt den Stand höchstens alle 8 Sekunden neu und zeichnet nur, wenn sich etwas geändert hat.
function xfrisch(q) {
  if (Date.now() - (xz[q] || 0) < 8000) return;
  xz[q] = Date.now(); const alt = JSON.stringify(XQ[q]());
  XL[q]().then(ok => { if (ok && JSON.stringify(XQ[q]()) != alt && ['einst', 'netz'].includes(seite) && !beschaeftigt()) alles(); });
}
const laedt = '<p class="m">Wird geladen …</p>', punkt = (p, t) => `<i class="p ${p}"></i> &nbsp;${t}`, wertVon = id => $('#' + id)?.value.trim() ?? '';
const xListe = (q, p, ph, t) => { const l = xhol(q, p); return `<div class="ch" style="margin:8px 0">${l.map((n, i) => `<button data-m="xl" data-w="${q}|${p}|${i}" data-sicher="Entfernen?" aria-label="${esc(n)} entfernen">${esc(n)}${I('x')}</button>`).join('') || '<span class="m">Noch nichts.</span>'}</div><div class="zweier ein1"><label class="lab">${t}<input class="feld" id="xl-${p}" placeholder="${esc(ph)}" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="xl" data-w="${q}|${p}|">Hinzufügen</button></div>`; };
// Dateien gehen unverändert hin, Dateien kommen zum Speichern zurück.
async function rohSende(p, b, kopf = {}) {
  let r; try { r = await fetch('api/' + p, { method: 'POST', headers: kopf, body: b }); } catch { throw new Error('Der Server ist nicht erreichbar.'); }
  if (r.status == 401) { tor('anmelden'); throw new Error(''); }
  if (!r.ok) { const j = await r.json().catch(() => null), e = new Error(j?.fehler?.replace(/\n/g, '. ') || 'Der Server hat einen Fehler gemeldet.'); e.code = r.status; throw e; }
  return r;
}

// IPv6, auf der Seite Netzwerk
const I6S = { prueft: ['g', 'Wird geprüft'], kein_ipv6: ['', 'Kein IPv6 im Netz'], gut: ['', 'Keine Lücke'], unklar: ['g', 'Noch unklar'], luecke: ['w', 'Geräte kommen am Blocker vorbei'] };
const ipv6Teil = () => {
  xfrisch('ipv6'); if (!I6) return laedt;
  const s = I6.stand, [p, t] = I6S[s.stufe] || ['g', ''];
  if (s.stufe == 'aus') return `<p class="m">${esc(s.text)}</p>`;
  return `<p style="margin-top:6px">${punkt(p, `<b>${t}</b>`)}</p><p class="m" style="margin-top:4px">${esc(s.text)}</p>${s.rat ? `<p style="margin-top:6px;max-width:72ch">${esc(s.rat)}</p>` : ''}${s.hinweise.map(h => `<p class="m s" style="margin-top:6px">${esc(h)}</p>`).join('')}
${s.stufe == 'luecke' && s.anleitungen.length ? auf('i6an', 'So stellst du deinen Router um', s.anleitungen.map(a => `<h3 style="margin-top:12px">${esc(a.router)}</h3><ol class="schritte" style="margin-top:6px">${a.schritte.map(x => `<li>${esc(x)}</li>`).join('')}</ol>`).join('')) : ''}
${xsch('ipv6', 'nennen', 'Sich selbst als DNS-Server ansagen', 'Der Server nennt den Geräten über IPv6 seine eigene Adresse. Nützlich, wenn der Router sich nicht umstellen lässt. Der Router sagt sich dabei weiter an.')}
${auf('i6er', 'Erweitert', `${xein('ipv6', 'adresse', 'Eigene IPv6-Adresse', 'Leer lassen, dann wählt der Server sie selbst.', 'fd00::5')}${s.router.map(r => ez(`Router ${esc(r.hersteller || r.mac)}`, `<span class="num">${esc(r.adresse)}</span>${r.dns?.length ? `, nennt als DNS-Server <span class="num">${r.dns.map(esc).join(', ')}</span>` : ', nennt keinen DNS-Server'}`, r.fremd?.length ? '<span class="wauf s">fremd</span>' : '')).join('')}`)}<button class="btn" data-m="i6neu" style="margin-top:12px">Noch einmal prüfen</button>`;
};

// Sicherung und Umzug
const autoTeil = () => {
  xfrisch('autosicherung'); if (!AU) return laedt;
  const e = AU.einstellungen, s = AU.stand, f = zeitp(s.fehler_zeit), g = zeitp(s.erfolg), n = zeitp(s.naechste), da = e.ziel == 'webdav' ? e.webdav.adresse : e.ordner;
  const zust = !da ? 'Lege zuerst fest, wohin gesichert wird.' : s.laeuft ? 'Sichert gerade …' : s.fehler && (!g || f > g) ? punkt('w', esc(s.fehler)) : g ? punkt('', `Zuletzt gesichert ${wann1(g)}`) + (n && e.an ? `, das nächste Mal ${wannN(n)}` : '') : e.an ? 'Noch nicht gelaufen' + (n ? `, das nächste Mal ${wannN(n)}` : '') : 'Ausgeschaltet';
  return `<h2 class="zw">Automatisch sichern</h2>${ez('Jede Nacht sichern', zust, da ? sw(e.an, 'xan', 'autosicherung|an', 'Jede Nacht sichern') : '')}${ez('Wohin', da ? `<span class="num fz">${esc(da)}</span>${e.verschluesselt ? ', verschlüsselt' : ', unverschlüsselt'}` : 'In einen Ordner oder in eine Cloud mit WebDAV, zum Beispiel Nextcloud.', `<button class="btn" data-m="asf">${da ? 'Ändern' : 'Festlegen'}</button>`)}${da ? `${ez('Uhrzeit', '', xfeld('autosicherung', 'uhrzeit', 'Uhrzeit der Sicherung', 'type="time"').replace('class="feld"', 'class="feld kurz"'))}${xwahl('autosicherung', 'behalten', 'So viele behalten', 'Ältere werden gelöscht.', mitListe([[7, '7 Stände'], [14, '14 Stände'], [30, '30 Stände'], [90, '90 Stände']], e.behalten, v => v + ' Stände'))}${s.hinweise.map(h => `<p class="m s" style="margin:6px 0">${esc(h)}</p>`).join('')}<button class="btn" data-m="asjetzt" style="margin-top:12px">Jetzt sichern</button>` : ''}`;
};
const wannN = d => (d.toDateString() == new Date().toDateString() ? 'heute' : d.toDateString() == new Date(Date.now() + 864e5).toDateString() ? 'morgen' : 'am ' + d.toLocaleDateString(LOC)) + ` um ${uhr(d)} Uhr`;
const sichForm = () => {
  const e = AU.einstellungen, s = AU.stand, w = e.ziel == 'webdav';
  return `<div class="kd" data-form>${FT('disk', 'var(--c1)')}<div><h2>Wohin sichern</h2></div>${zu}</div><label class="lab">Ziel<select class="feld" id="asziel">${optl([['ordner', 'Ordner auf dem Server oder NAS'], ['webdav', 'Cloud mit WebDAV']], e.ziel)}</select></label>
<div id="aso" ${w ? 'hidden' : ''}>${wf('asord', 'Ordner', e.ordner, '/mnt/sicherung')}<p class="m s" style="margin:-6px 0 16px">Ein Ordner auf derselben Platte hilft nicht, wenn sie ausfällt. Binde besser ein NAS ein.</p></div>
<div id="asw" ${w ? '' : 'hidden'}>${wf('asadr', 'WebDAV-Adresse', e.webdav.adresse, 'https://cloud.beispiel.de/remote.php/dav/files/…')}${wf('asben', 'Benutzername', e.webdav.benutzer)}${wf('aspw', 'Passwort' + (s.passwort_hinterlegt ? ', leer lassen zum Behalten' : ''), '', '', 'type="password"')}<p class="m s" style="margin:-6px 0 16px">Lege dafür in deiner Cloud ein eigenes App-Passwort an.</p></div>
<label class="hak"><input type="checkbox" id="asver" ${e.verschluesselt ? 'checked' : ''}><span>Sicherung verschlüsseln</span></label><div id="ask" ${e.verschluesselt ? '' : 'hidden'}>${wf('asken', 'Kennwort der Sicherung' + (s.kennwort_hinterlegt ? ', leer lassen zum Behalten' : ''), '', '', 'type="password"')}<p class="m s" style="margin:-6px 0 16px">Schreib es dir auf. Ohne dieses Kennwort lässt sich die Sicherung nicht mehr einspielen.</p></div>${fehlz()}<div class="zeile" style="margin-top:16px"><button class="btn h" data-m="assp">Speichern und testen</button></div>`;
};
const impZahl = [['listen', 'Liste', 'Listen'], ['blockiert', 'blockierte Domain', 'blockierte Domains'], ['erlaubt', 'erlaubte Domain', 'erlaubte Domains'], ['namen', 'eigener Name', 'eigene Namen'], ['weiterleiten', 'Weiterleitung', 'Weiterleitungen'], ['geraete', 'Gerät', 'Geräte'], ['gruppen', 'Gruppe', 'Gruppen'], ['anbieter', 'DNS-Anbieter', 'DNS-Anbieter']];
const impTeil = () => {
  const x = IMP?.inhalt, l = x ? impZahl.filter(([k]) => x[k]?.length) : [];
  return `<h2 class="zw">Umzug von AdGuard Home oder Pi-hole</h2>${!x ? ez('Einstellungen übernehmen', 'Bei AdGuard Home die Datei AdGuardHome.yaml, bei Pi-hole die Datei aus „Teleporter“. Du siehst zuerst eine Vorschau.', `<label class="btn">Datei wählen<input type="file" id="impf" class="weg0"></label>`) : `<div class="satz2 imp"><b>${esc(x.quelle || IMP.name)}: das kommt dazu</b>${l.length ? `<ul class="rat">${l.map(([k, e, m]) => `<li>${zahlw(x[k].length, e, m)}</li>`).join('')}</ul>` : '<p>Nichts, was sich übernehmen lässt.</p>'}${IMP.hinweise.length ? auf('impk', zahlw(IMP.hinweise.length, 'Hinweis', 'Hinweise'), `<ul class="rat">${IMP.hinweise.slice(0, 100).map(h => `<li class="s">${esc(h)}</li>`).join('')}</ul>`) : ''}<p class="m s" style="margin-top:8px">Deine jetzigen Einstellungen bleiben erhalten.</p><div class="zeile" style="margin-top:12px">${l.length ? '<button class="btn h" data-m="impja">Übernehmen</button>' : ''}<button class="btn" data-m="impnein">Abbrechen</button></div></div>`}`;
};
const einspielTeil = () => ez('Sicherung einspielen', sichD ? `Ersetzt alle Einstellungen durch „${esc(sichD.name)}“.${sichK ? ' Sie ist verschlüsselt.' : ''}` : 'Wähle eine Datei, die du hier heruntergeladen hast oder die automatisch entstanden ist.', sichD ? `<div class="kn">${sichK ? '<input class="feld kurz" id="sichk" type="password" placeholder="Kennwort" aria-label="Kennwort der Sicherung" autocomplete="off">' : ''}<button class="btn h" data-m="sich" data-sicher="Alles ersetzen?">Einspielen</button></div>` : '<label class="btn">Datei wählen<input type="file" id="sichf" accept=".json,.dnssicherung,application/json" class="weg0"></label>');

// Unterwegs
const uwFertig = e => e.name && (e.zertifikat.art == 'acme' ? e.zertifikat.zugestimmt : e.zertifikat.kette);
const unterwegsTeil = () => {
  xfrisch('unterwegs'); if (!UW) return laedt;
  const e = UW.einstellungen, s = UW.stand, c = s.zertifikat, da = uwFertig(e), f = s.fehler || (e.an ? c.fehler : '');
  const zust = !da ? 'Richte zuerst Adresse und Zertifikat ein.' : !e.an ? 'Ausgeschaltet' : f ? punkt('w', esc(f)) : s.doh || s.dot ? punkt('', `Läuft, ${zahlw(s.anfragen, 'Anfrage', 'Anfragen')} seit dem Start${s.abgelehnt ? `, ${z(s.abgelehnt)} abgewiesen` : ''}`) : 'Startet gerade …';
  return `<p class="m" style="max-width:72ch">Dein Handy fragt dann auch im Mobilfunk oder in fremden WLANs diesen Server. Dafür muss er aus dem Internet erreichbar sein. Antworten bekommen nur Geräte, die du hier einträgst.</p>${ez('Zugang von unterwegs', zust, da ? sw(e.an, 'xan', 'unterwegs|an', 'Zugang von unterwegs') : '')}${ez('Adresse und Zertifikat', da ? `<span class="num fz">${esc(e.name)}</span>${c.da ? `, Zertifikat gültig bis ${zeitp(c.bis)?.toLocaleDateString(LOC)}` : e.zertifikat.art == 'acme' ? ', Zertifikat von Let’s Encrypt' : ''}` : 'Du brauchst eine eigene Domain, die auf deinen Anschluss zeigt.', `<button class="btn" data-m="uwf">${da ? 'Ändern' : 'Einrichten'}</button>`)}
${da ? `<h2 class="zw">Geräte unterwegs</h2>${UW.zugaenge.map(x => ez(esc(x.name), 'Regeln wie ' + esc(gname(x.geraet)) + (x.an ? '' : ', ausgeschaltet'), `<div class="kn"><button class="btn" data-m="uwz" data-w="${esc(x.id)}">Einrichten</button>${sw(x.an, 'uwan', x.id, x.name)}</div>`)).join('') || '<p class="m" style="margin-top:6px">Noch keines.</p>'}<button class="btn" data-m="uwz" data-w="" style="margin-top:12px">Gerät hinzufügen</button>
${auf('uwerw', 'Erweitert', `${xein('unterwegs', 'doh', 'DNS over HTTPS lauscht auf', 'Leer schaltet es aus.', ':443')}${xein('unterwegs', 'doh_port', 'Port von außen für HTTPS', 'Nur ändern, wenn dein Router einen anderen Port hierher leitet.', '443')}${xein('unterwegs', 'dot', 'DNS over TLS lauscht auf', 'Das private DNS von Android braucht ihn, von außen immer auf Port 853. Leer schaltet es aus.', ':853')}${xsch('unterwegs', 'quic', 'Auch QUIC und HTTP/3', 'Schneller bei schlechtem Empfang. Nutzt dieselben Ports über UDP.')}${xein('unterwegs', 'anfragen_je_minute', 'Höchstens je Gerät und Minute', '', '600')}`)}` : ''}`;
};
const uwForm = () => {
  const e = UW.einstellungen, c = e.zertifikat, a = c.art == 'acme';
  return `<div class="kd" data-form>${FT('globe', 'var(--c1)')}<div><h2>Adresse und Zertifikat</h2></div>${zu}</div>${wf('uwname', 'Öffentlicher Name', e.name, 'dns.beispiel.de')}<label class="lab">Zertifikat<select class="feld" id="uwart">${optl([['datei', 'Eigenes, als Datei auf dem Server'], ['acme', 'Automatisch von Let’s Encrypt']], c.art)}</select></label>
<div id="uwd" ${a ? 'hidden' : ''}>${wf('uwk', 'Datei mit der Zertifikatskette', c.kette, '/etc/ssl/dns/fullchain.pem')}${wf('uws', 'Datei mit dem Schlüssel', c.schluessel, '/etc/ssl/dns/privkey.pem')}<p class="m s" style="margin:-6px 0 16px">Für das private DNS von Android muss das Zertifikat auch für alle Namen davor gelten, zum Beispiel *.dns.beispiel.de.</p></div>
<div id="uwa" ${a ? '' : 'hidden'}><p class="m s" style="margin-bottom:12px">Der Server muss dafür von außen auf Port 443 erreichbar sein. Das private DNS von Android geht damit nicht, iPhone, Mac und Browser schon.</p>${wf('uwm', 'E-Mail für Warnungen, freiwillig', c.mail)}<label class="hak"><input type="checkbox" id="uwz" ${c.zugestimmt ? 'checked' : ''}><span>Ich stimme den <a href="https://letsencrypt.org/repository/" target="_blank" rel="noopener noreferrer">Nutzungsbedingungen von Let’s Encrypt</a> zu.</span></label></div>${fehlz()}<div class="zeile" style="margin-top:16px"><button class="btn h" data-m="uwsp">Speichern</button></div><p class="m s" style="margin-top:14px">Leite im Router nur die Ports 443 und 853 hierher, jeweils TCP und UDP. Den normalen DNS-Port 53 gib nie frei.</p>`;
};
const uwRand = () => {
  const id = wahl.slice(3), x = UW.zugaenge.find(y => y.id == id), l = D.filter(d => !d.neu && !SELBST(d)), felder = `${wf('uwn', 'Name', x?.name || '', 'Handy Mia')}<label class="lab">Regeln wie bei<select class="feld" id="uwg">${optl(l.map(d => [d.id, d.name]), x?.geraet)}</select></label>`;
  if (!x) return `<div class="kd" data-form>${FT('phone', 'var(--c1)')}<div><h2>Gerät unterwegs</h2></div>${zu}</div>${l.length ? `${felder}${fehlz()}<button class="btn h" data-m="uwzsp" data-w="" style="width:100%">Hinzufügen</button>` : '<p class="m">Benenne zuerst unter „Geräte“ das Handy oder den Laptop.</p>'}`;
  const e = UW.einstellungen, c = UW.stand.zertifikat;
  return `<div class="kd" data-form>${FT(ger(x.geraet)?.sy || 'phone', 'var(--c1)')}<div><h2>${esc(x.name)}</h2><span class="m">Unterwegs geschützt</span></div>${zu}</div><p class="hold">Die Adressen unten gehören nur auf dieses eine Gerät. Wer sie kennt, kann damit hier nachfragen.</p>
<div class="ab"><h3>iPhone, iPad und Mac</h3><p class="m s" style="margin-bottom:10px">Öffne diese Seite auf dem Gerät, lade das Profil und bestätige es in den Einstellungen. Es ist nicht signiert, darauf weist das Gerät hin.</p>${wf('uwlan', 'WLANs, in denen es ruht, mit Komma getrennt', '', 'Name deines WLANs zu Hause')}<button class="btn" data-m="uwpro" data-w="${esc(x.id)}">Profil laden</button></div>
<div class="ab"><h3>Android</h3>${e.dot && e.zertifikat.art != 'acme' && (c.platzhalter || !c.da) ? `<p class="m s" style="margin-bottom:8px">Einstellungen, Netzwerk, Privates DNS. Trage dort als Hostname ein:</p>${kopBox(x.android, 'Hostname für Android')}` : `<p class="m s">Geht gerade nicht. Dafür braucht der Server DNS over TLS und ein Zertifikat, das auch für *.${esc(e.name)} gilt.</p>`}</div>
<div class="ab"><h3>Browser</h3>${e.doh ? `<p class="m s" style="margin-bottom:8px">In den Einstellungen unter „Sicheres DNS“ als eigenen Anbieter eintragen:</p>${kopBox(x.doh, 'Adresse für Browser')}` : '<p class="m s">DNS over HTTPS ist ausgeschaltet.</p>'}</div>${e.quic && e.dot && e.zertifikat.art != 'acme' && (c.platzhalter || !c.da) ? `<div class="ab"><h3>Apps und Router mit DNS over QUIC</h3><p class="m s" style="margin-bottom:8px">Zum Beispiel AdGuard oder manche Router:</p>${kopBox(x.quic, 'Adresse für DNS over QUIC')}</div>` : ''}
${auf('uwae', 'Name und Regeln ändern', `<div style="margin-top:10px">${felder}<button class="btn h" data-m="uwzsp" data-w="${esc(x.id)}" style="width:100%">Speichern</button></div>`)}${fehlz()}<button class="btn" data-m="uwneu" data-w="${esc(x.id)}" data-sicher="Alte Adressen ungültig machen?" style="width:100%;margin-top:14px">Gerät verloren? Neue Adressen erzeugen</button><button class="btn rot" data-m="uwweg" data-w="${esc(x.id)}" data-sicher="Wirklich entfernen?" style="width:100%;margin-top:9px">Entfernen</button>`;
};
const uwSende = (x, mehr = {}) => api('PUT', 'unterwegs/zugaenge', { id: x.id, name: x.name, geraet: x.geraet, an: x.an, ...mehr });

// Webfilter
const WFE = { erlaubt: ['ok', 'Erlaubt'], blockiert: ['stop', 'Blockiert'], durchgereicht: ['schloss', 'Ungeöffnet durchgelassen'], gescheitert: ['x', 'Gescheitert'], abgelehnt: ['x', 'Abgelehnt'] };
const filterTeil = () => {
  xfrisch('webfilter'); if (!WF) return laedt;
  const e = WF.einstellungen, s = WF.stand, host = e.server || location.hostname, h6 = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host, l = D.filter(d => !d.neu && !SELBST(d));
  return `<p class="m" style="max-width:72ch">Zeronado sieht nur Domains. Der Webfilter sieht ganze Adressen und entfernt auch Werbung, die von derselben Domain kommt wie die Seite. Er wirkt nur auf Geräten, auf denen du ihn einträgst.</p>${ez('Webfilter', !e.an ? 'Ausgeschaltet' : s.fehler ? punkt('w', esc(s.fehler)) : s.laeuft ? punkt('', `Läuft mit ${z(s.regeln)} Regeln, ${z(s.zaehler.blockiert)} von ${z(s.zaehler.anfragen)} Anfragen blockiert`) : 'Startet gerade …', sw(e.an, 'xan', 'webfilter|an', 'Webfilter'))}${e.an && WF.listen_fehler ? `<p class="hold">Eine Liste ließ sich nicht laden: ${esc(WF.listen_fehler)}</p>` : ''}
${e.an ? `<h2 class="zw">Auf dem Gerät eintragen</h2><p class="m" style="margin:4px 0 10px;max-width:72ch">In den WLAN-Einstellungen des Geräts bei „Proxy“ die automatische Einrichtung wählen und diese Adresse eintragen. Fällt der Server aus, geht das Gerät von selbst ohne ihn ins Internet.</p>${kopBox(`http://${h6}:${s.port || 8118}/proxy.pac`, 'Adresse für die automatische Einrichtung')}
<h2 class="zw">Verschlüsselte Seiten</h2>${ez('Auch HTTPS-Seiten prüfen', e.https ? (s.oeffnet ? punkt('w', 'Eingeschaltet. Der Server kann auf den gewählten Geräten mitlesen.') : 'Eingeschaltet, wirkt aber erst mit mindestens einem Gerät und einer Domain.') : 'Fast alle Seiten sind verschlüsselt. Dort filtert er nur, wenn du ihm das Mitlesen ausdrücklich erlaubst.', e.https ? sw(true, 'xan', 'webfilter|https', 'Auch HTTPS-Seiten prüfen') : '<button class="btn" data-m="wfh">Ansehen</button>')}
${e.https ? `<div class="ab" style="margin-top:14px"><h3>Auf welchen Geräten</h3><div class="ch">${l.map(d => `<button data-m="wfg" data-w="${esc(d.id)}" aria-pressed="${e.geraete.includes(d.id)}">${FI(d.sy, gfarbe(d))}${esc(d.name)}</button>`).join('')}</div></div>${xwahl('webfilter', 'auswahl', 'Welche Seiten', 'Banken, Gesundheit und Behörden bleiben soweit bekannt immer verschlossen.', [['liste', 'Nur die ausgewählten'], ['alle', 'Alle außer Ausnahmen']])}${e.auswahl == 'alle' ? '<p class="hold">Die Liste der Ausnahmen ist nie vollständig. Sicherer ist es, nur einzelne Seiten auszuwählen.</p>' : ''}<div class="ab" style="margin-top:14px"><h3>${e.auswahl == 'alle' ? 'Diese Seiten nie öffnen' : 'Diese Seiten prüfen'}</h3>${xListe('webfilter', e.auswahl == 'alle' ? 'ausnahmen' : 'domains', 'beispiel.de', 'Domain')}</div>
<div class="ab"><h3>Zertifikat für die Geräte</h3><p class="m s" style="margin-bottom:10px;max-width:72ch">Installiere es auf jedem gewählten Gerät und vergleiche vorher den Fingerabdruck. Android-Apps nehmen es meist nicht an, Browser schon. Firefox führt eine eigene Liste.</p>${s.fingerabdruck ? `<p class="num s fz">SHA-256: ${esc(s.fingerabdruck)}</p>` : ''}<div class="hknopf"><a class="btn" href="api/webfilter/zertifikat?form=crt" download>Zertifikat laden</a><button class="btn rot" data-m="wfz" data-sicher="Altes ungültig machen?">Neues erzeugen</button></div></div>` : ''}
${auf('wfpro', 'Letzte Anfragen', WF.protokoll.slice(0, 40).map(x => { const [sy, t] = WFE[x.entscheidung] || ['globe', x.entscheidung]; return `<div class="wfz"><span class="m num s">${uhr(new Date(x.zeit))}</span><span class="cut" title="${esc(x.host + x.pfad)}">${esc(x.host)}<span class="m">${esc(x.pfad)}</span></span><span class="m s">${esc(x.wer)}</span><span class="s">${I(sy)}${esc(t)}</span></div>`; }).join('') || '<p class="m" style="margin-top:6px">Noch keine.</p>')}
${auf('wferw', 'Erweitert', `<div class="ab" style="margin-top:10px"><h3>Filterlisten</h3>${WF.listen.map((a, i) => ez(`<span class="fz">${esc(a)}</span>`, '', `<button class="btn rot" data-m="wfl" data-w="${i}">Entfernen</button>`)).join('')}<div class="zweier ein1"><label class="lab">Adresse einer Liste<input class="feld" id="wfln" placeholder="https://" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="wfl" data-w="">Hinzufügen</button></div></div>${e.https && e.auswahl != 'alle' ? `<div class="ab"><h3>Diese Seiten nie öffnen</h3><p class="m s">Zum Beispiel für Apps, die danach nicht mehr gehen.</p>${xListe('webfilter', 'ausnahmen', 'beispiel.de', 'Domain')}</div>` : ''}${xein('webfilter', 'adresse', 'Lauscht auf', 'Gib diesen Port nie ins Internet frei.', ':8118')}${xein('webfilter', 'server', 'Adresse dieses Servers', 'Leer lassen, außer der Server läuft in Docker.', '192.168.1.5')}${xsch('webfilter', 'interne_ziele', 'Ziele im Heimnetz erlauben', 'Ausgeschaltet kommt niemand über den Proxy in andere Netze bei dir.')}`)}` : ''}`;
};
const wfWarn = () => `<div class="kd" data-form>${FT('schloss', 'var(--warnp)')}<div><h2>HTTPS-Seiten prüfen</h2></div>${zu}</div><p class="hold">Der Server kann dann auf den gewählten Geräten alles mitlesen, auch Passwörter und Nachrichten.</p><ul class="rat"><li>Nimm nur eigene Geräte, und nur mit Wissen der Menschen, die sie benutzen.</li><li>Du installierst auf jedem Gerät ein eigenes Zertifikat. Damit vertraut es diesem Server für alle Webseiten. Wer den Server übernimmt, kann sich dort als jede Seite ausgeben.</li><li>Manche Apps nehmen nur ihr eigenes Zertifikat an und gehen danach nicht mehr. Dafür gibt es Ausnahmen.</li><li>Banken, Gesundheit und Behörden bleiben verschlossen, soweit sie bekannt sind. Die Liste ist nie vollständig.</li></ul><p class="m s" style="margin:14px 0">Geöffnet wird erst etwas, wenn du danach Geräte und Seiten auswählst. Ausschalten geht jederzeit. Entferne dann auch das Zertifikat von den Geräten.</p><button class="btn h" data-m="wfhan" style="width:100%">Verstanden, einschalten</button>`;

const zRand = () => {
  if (seite != 'einst' || !wahl) return;
  if (wahl == 'asf' && AU) return sichForm();
  if (wahl == 'uwf' && UW) return uwForm();
  if (wahl.startsWith?.('uw:') && UW) return uwRand();
  if (wahl == 'wfh') return wfWarn();
};

const ZM = {
  xl: w => { const [q, p, i] = w.split('|'), l = [...xhol(q, p)]; if (i === '') { const v = wertVon('xl-' + p).toLowerCase(); if (!v) return; l.push(v); } else l.splice(+i, 1); xsetze(q, p, l, i === '' ? 'Hinzugefügt' : 'Entfernt'); },
  i6neu: () => tu(async () => { await api('POST', 'ipv6/pruefen'); await XL.ipv6(); }, 'Die Prüfung läuft'),
  asf: () => waehle('asf'),
  assp: () => inForm(async () => {
    const pw = $('#aspw').value, ken = $('#asken').value, ver = $('#asver').checked, ziel = $('#asziel').value;
    if (ver && !ken && !AU.stand.kennwort_hinterlegt) throw new Error('Wähle ein Kennwort für die Sicherung.');
    await api('PUT', 'autosicherung', { ziel, verschluesselt: ver, ...(ziel == 'ordner' ? { ordner: wertVon('asord') } : { webdav: { adresse: wertVon('asadr'), benutzer: wertVon('asben') } }) });
    if (ziel == 'webdav' && pw) await api('PUT', 'autosicherung/geheimnis/webdav', { wert: pw });
    if (ver && ken) await api('PUT', 'autosicherung/geheimnis/kennwort', { wert: ken });
    await XL.autosicherung(); await api('POST', 'autosicherung/test'); await XL.autosicherung();
  }, 'Das Ziel funktioniert'),
  async asjetzt(_, b) { b.disabled = true; b.textContent = 'Sichert …'; try { await api('POST', 'autosicherung/jetzt'); sag('Gesichert'); } catch (e) { schlecht(e.message); } await XL.autosicherung(); alles(); },
  async sich() {
    try {
      const k = $('#sichk')?.value, r = await (await rohSende('sicherung', sichD.datei, { 'Content-Type': 'application/octet-stream', ...(k ? { 'X-Kennwort': encodeURIComponent(k) } : {}) })).json().catch(() => null);
      sichD = null; sichK = false; await lade(); alles(); sag(r?.dhcp_aus ? 'Eingespielt. Der DHCP-Server blieb zur Sicherheit aus, schalte ihn unter „Netzwerk“ ein.' : 'Sicherung eingespielt');
    } catch (e) { if (e.code == 428) { sichK = true; alles(); $('#sichk')?.focus(); } else if (e.message) { alles(); schlecht(e.message); } }
  },
  impja: () => tu(async () => { await rohSende(`import?name=${enc(IMP.name)}&uebernehmen=1`, IMP.datei); IMP = null; }, 'Übernommen'),
  impnein: () => { IMP = null; alles(); },
  uwf: () => waehle('uwf'),
  uwsp: () => inForm(async () => {
    const art = $('#uwart').value, dot = UW.einstellungen.dot;
    await api('PUT', 'unterwegs', { name: wertVon('uwname').toLowerCase(), dot: art == 'acme' ? '' : dot || (UW.einstellungen.zertifikat.art == 'acme' ? ':853' : ''), zertifikat: { art, kette: wertVon('uwk'), schluessel: wertVon('uws'), mail: wertVon('uwm'), zugestimmt: $('#uwz').checked } });
    await XL.unterwegs();
  }, 'Gespeichert'),
  uwz: w => waehle('uw:' + w),
  uwzsp: w => { const x = UW.zugaenge.find(y => y.id == w) || { id: '', an: true }; inForm(async () => { await uwSende(x, { name: wertVon('uwn'), geraet: $('#uwg').value }); await XL.unterwegs(); }, w ? 'Gespeichert' : 'Hinzugefügt. Tippe auf „Einrichten“, um es auf dem Gerät einzutragen.'); },
  uwan: w => { const x = UW.zugaenge.find(y => y.id == w); tu(async () => { await uwSende(x, { an: !x.an }); await XL.unterwegs(); }, x.name + (x.an ? ' ausgeschaltet' : ' eingeschaltet')); },
  uwneu: w => tu(async () => { await uwSende(UW.zugaenge.find(y => y.id == w), { neue_kennung: true }); await XL.unterwegs(); rand(); }, 'Die alten Adressen gelten nicht mehr. Richte das Gerät neu ein.'),
  uwweg: w => inForm(async () => { await api('DELETE', 'unterwegs/zugaenge/' + enc(w)); await XL.unterwegs(); }, 'Entfernt'),
  async uwpro(w) {
    try {
      const e = UW.einstellungen, r = await rohSende(`unterwegs/zugaenge/${enc(w)}/profil`, JSON.stringify({ art: e.doh ? 'HTTPS' : 'TLS', wlans: wertVon('uwlan').split(',').map(x => x.trim()).filter(Boolean) }), { 'Content-Type': 'application/json' });
      const a = document.createElement('a'); a.href = URL.createObjectURL(await r.blob()); a.download = 'zeronado.mobileconfig'; a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 60000);
    } catch (x) { if (x.message) schlecht(x.message); }
  },
  wfh: () => waehle('wfh'),
  wfhan: () => inForm(async () => { await api('PUT', 'webfilter', { einstellungen: { https: true } }); await XL.webfilter(); }, 'Eingeschaltet. Wähle jetzt Geräte und Seiten.'),
  wfg: w => { const l = WF.einstellungen.geraete; xsetze('webfilter', 'geraete', l.includes(w) ? l.filter(x => x != w) : [...l, w]); },
  wfz: () => tu(async () => { await api('POST', 'webfilter/zertifikat'); await XL.webfilter(); }, 'Neues Zertifikat erzeugt. Installiere es auf allen Geräten neu und entferne das alte.'),
  wfl: w => { const alt = WF.listen, l = [...alt], setz = async x => { await api('PUT', 'webfilter', { listen: x, einstellungen: {} }); await XL.webfilter(); }; if (w === '') { const v = wertVon('wfln'); if (!v) return; l.push(v); } else l.splice(+w, 1); tu(() => setz(l), w === '' ? 'Liste hinzugefügt' : 'Entfernt', () => setz(alt)); }
};
document.addEventListener('change', async e => {
  const t = e.target;
  if (t.id == 'asziel') { $('#aso').hidden = t.value != 'ordner'; $('#asw').hidden = t.value != 'webdav'; }
  else if (t.id == 'asver') $('#ask').hidden = !t.checked;
  else if (t.id == 'uwart') { $('#uwd').hidden = t.value != 'datei'; $('#uwa').hidden = t.value != 'acme'; }
  else if (t.id == 'impf' && t.files[0]) {
    const datei = t.files[0];
    try { IMP = { ...await (await rohSende('import?name=' + enc(datei.name), datei)).json(), name: datei.name, datei }; } catch (x) { IMP = null; if (x.message) schlecht(x.message); }
    alles();
  }
});
