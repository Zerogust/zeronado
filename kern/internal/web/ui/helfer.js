'use strict';
// Rechte Spalte, solange nichts ausgewählt ist: hilft bei dem, was die Seite
// gerade zeigt. Was allgemein ansteht, steht nur auf der Übersicht.

// Wege zu einem DNS-Anbieter: Kurzname, Name, üblicher Port
let atLauf = false;
const atWert = x => S0.anbieter_tempo?.werte?.find(w => w.adresse == x.adresse && (w.protokoll || '') == (x.protokoll || ''));
const atText = x => { const w = x.an && atWert(x); return !w ? '' : w.ok ? ', ' + dtMs(w.ms) : ', hat beim Messen nicht geantwortet'; };
const atTeil = (a, an) => { const d = zeitp(S0.anbieter_tempo?.zeit); return an.length < 2 ? '' : ez('Schnellsten Anbieter zuerst fragen', `Misst einmal am Tag und ordnet die Liste. Kleine Unterschiede ändern nichts, unverschlüsselte bleiben immer hinten.${d ? ' Zuletzt gemessen ' + wann1(d) + '.' : ''}`, `<div class="kn"><button class="btn" data-m="aordne" ${atLauf ? 'disabled' : ''}>${atLauf ? 'Misst …' : 'Jetzt messen'}</button>${sw(a.nach_tempo, 'atempo', '', 'Schnellsten Anbieter zuerst fragen')}</div>`); };
const PROT = { '': ['TLS', 'DNS over TLS', 853], quic: ['QUIC', 'DNS over QUIC', 853], https: ['HTTPS', 'DNS over HTTPS', 443], h3: ['HTTP/3', 'DNS over HTTP/3', 443] };
const ipA = a => a.replace(/:\d+$/, ''), portA = a => +(a.match(/:(\d+)$/)?.[1] || 0);
const protName = x => x.unverschluesselt ? 'Unverschlüsselt' : (PROT[x.protokoll || ''] || PROT[''])[1];
const anbWege = x => S0.anbieter_katalog.find(k => ipA(k.adresse) == ipA(x.adresse))?.wege || Object.keys(PROT);
const protWahl = (x, i) => { const l = anbWege(x), p = x.protokoll || ''; return x.unverschluesselt || l.length < 2 && l.includes(p) ? '' : `<select class="feld protw" data-anbp="${i}" aria-label="Verschlüsselung bei ${esc(x.name)}">${optl(mitListe(l.map(k => [k, PROT[k][0]]), p, () => PROT[p][0]), p)}</select>`; };
function setzeProt(x, p) {
  if (portA(x.adresse) == PROT[x.protokoll || ''][2]) x.adresse = ipA(x.adresse) + ':' + PROT[p][2]; // ein eigener Port bleibt
  if (p) x.protokoll = p; else delete x.protokoll;
  if (p != 'https' && p != 'h3') delete x.pfad;
}
document.addEventListener('change', e => {
  const i = e.target.dataset?.anbp; if (i === undefined || !S0) return;
  const p = e.target.value, n = S0.aufloesung.anbieter[i].name, [f, r] = aufl(a => setzeProt(a.anbieter[i], p));
  tu(f, `${n} wird jetzt über ${PROT[p][1]} gefragt`, r).then(ok => ok ? dtTeste(false) : alles());
});
Object.assign(MK, {
  aschnell: () => { const an = !S0.aufloesung.schnell, [f, r] = aufl(a => a.schnell = an); tu(f, an ? 'Neue Namen werden jetzt gleichzeitig beim Anbieter gefragt' : 'Der Anbieter wird nur noch gefragt, wenn das eigene Auflösen scheitert', r); },
  atempo: () => { const an = !S0.aufloesung.nach_tempo, [f, r] = aufl(a => a.nach_tempo = an); tu(f, an ? '' : 'Die Reihenfolge bleibt jetzt, wie du sie festlegst', r).then(ok => ok && an && MK.aordne()); },
  aordne: async () => {
    if (atLauf) return; atLauf = true; alles();
    try { const r = await api('POST', 'aufloesung/ordnen', {}, 40000); await lade(); const e = S0.aufloesung.anbieter.find(x => x.an); sag(r.geaendert ? `${e.name} antwortet am schnellsten und wird jetzt zuerst gefragt` : S0.aufloesung.nach_tempo ? 'Gemessen, die Reihenfolge passt schon' : 'Gemessen'); } catch (e) { if (e.message) schlecht(e.message); } finally { atLauf = false; alles(); }
  },
  akat: w => { const { text, wege, ...x } = S0.anbieter_katalog[+w], [f, r] = aufl(a => a.anbieter.push({ ...x, an: true })); tu(f, x.name + ' hinzugefügt', r); },
  aeigen: () => {
    const art = $('#aprot').value, klar = art == '-', roh = $('#atls').value.trim().replace(/^[a-z0-9]+:\/\//i, ''), [tls, ...rest] = roh.split('/'), pfad = rest.join('/').replace(/[?{].*$/, ''), ip = $('#aip').value.trim();
    if (!ip) return schlecht('Trage die IP-Adresse des DNS-Servers ein.');
    if (!klar && !tls) return schlecht('Trage den Namen ein, auf den das Zertifikat des Servers ausgestellt ist, zum Beispiel dns.beispiel.de.');
    const x = { name: $('#aname').value.trim() || (klar ? ip : tls), adresse: mitPort(ip, klar ? 53 : PROT[art][2]), tls_name: klar ? '' : tls, an: true };
    if (klar) x.unverschluesselt = true; else if (art) x.protokoll = art;
    if ((art == 'https' || art == 'h3') && pfad && pfad != 'dns-query') x.pfad = '/' + pfad;
    const [f, r] = aufl(a => a.anbieter.push(x)); tu(f, 'DNS-Server hinzugefügt', r);
  },
  rvorl: w => { const [, x] = regelVorlagen()[+w] || []; if (x) neueRegel(structuredClone(x)); },
  einst: w => { einT = w; geh('einst'); }
});

// Bausteine
const hK = (t, x) => `<h2>${t}</h2><p class="m" style="margin:6px 0 18px">${x}</p>`;
const hA = (t, x) => x ? `<div class="ab"><h3>${t}</h3>${x}</div>` : '';
const hP = l => l.map(p => `<div class="pr"><span>${p[0]}</span><span class="num" style="overflow-wrap:anywhere">${p[1]}</span></div>`).join('');
// Zeile: [Text, Zahl, Attribut für einen Knopf, Farbe]
const hB = (l, c = 'var(--c1)') => { const m = Math.max(1, ...l.map(x => x[1])); return l.map(x => { const t = x[2] ? 'button' : 'div'; return `<${t} class="top ${x[2] ? 'topk' : ''}" ${x[2] || ''}><span class="cut">${esc(x[0])}</span><span class="m num s">${z(x[1])}</span><span class="bar"><i style="width:${x[1] / m * 100}%;background:${x[3] || c}"></i></span></${t}>`; }).join(''); };
const hL = l => `<ul class="rat">${l.map(x => `<li>${x}</li>`).join('')}</ul>`;
const zaehl = (l, f) => { const o = {}; l.forEach(x => { const k = f(x); if (k) o[k] = (o[k] || 0) + 1; }); return Object.entries(o).sort((a, b) => b[1] - a[1]); };
const heuteGrund = () => { const o = {}; Object.values(heute.geraete).forEach(s => Object.entries(s.g || {}).forEach(([k, n]) => o[k] = (o[k] || 0) + n)); return Object.entries(o).filter(x => x[1]).sort((a, b) => b[1] - a[1]); };
const heuteWege = () => { const w = [0, 0, 0, 0, 0]; Object.values(heute.geraete).forEach(s => (s.a || []).forEach(a => a.w.forEach((n, i) => w[i] += n))); return w; };
const echteD = () => D.filter(d => !SELBST(d));

const regelVorlagen = () => {
  const g = S0.gruppen.find(x => x.id == 'kinder') || (admin() ? null : S0.gruppen[0]), wer = g ? ['g:' + g.id] : [], fuer = g ? ` für ${g.name}` : '';
  return [['Social Media ab 20 Uhr sperren' + fuer, { kat: ['Social Media'], wer, von: '20:00', bis: '06:00' }], ['Spiele nur am Wochenende' + fuer, { kat: ['Spiele'], wer, tage: [0, 1, 2, 3, 4] }], ...(admin() ? [['Glücksspiel für alle sperren', { kat: ['Glücksspiel'], wer: ['alle'] }], ['Umgehen über fremdes DNS sperren', { kat: ['Fremdes DNS'], wer: ['alle'] }]] : [])]
    .filter(([, x]) => (S0.kategorien || []).includes(x.kat[0]) && !regeln.some(r => r.an && r.tat == 'b' && r.kat.includes(x.kat[0])));
};

const EHILFE = {
  allg: () => hK('Nur auf diesem Gerät', 'Sprache und Aussehen stellt jeder für sich ein. Andere sehen die Oberfläche weiter so, wie sie es gewählt haben.') + hA('Ohne Admin-Rechte', '<p class="m">Alle anderen finden dieselbe Auswahl oben rechts im eigenen Konto.</p>'),
  block: () => { const l = heuteGrund().filter(x => /^(Betrugs|Heimnetz-S)/.test(x[0])); return hK('Betrug und Heimnetz', 'Beides wirkt zusätzlich zu den Listen, auch bei Seiten, die noch auf keiner stehen.') + hA('Heute aufgehalten', l.length ? hB(l, 'var(--bad)') : '<p class="m">Nichts. Das ist der Normalfall.</p>') + hA('Eine Seite fehlt?', '<p class="m">Trage sie links unter „Ausnahmen“ ein. Dann prüft sie der Betrugsschutz nicht mehr.</p>'); },
  jugend: () => { const l = E0().dns.safesearch, d = echteD().filter(x => stufe(l, x) >= 0); return hK('Jugendschutz', 'Er filtert die Treffer der Suchmaschinen. Ganze Seiten sperrst du unter „Dienste“.') + hA('Gilt gerade für', `<p class="m">${d.length ? esc(und(d.slice(0, 8).map(x => x.name))) + (d.length > 8 ? ` und ${d.length - 8} weitere` : '') : 'Noch kein Gerät. Wähle links Geräte oder Gruppen aus.'}</p>`) + hA('So prüfst du es', '<p class="m">Öffne auf dem Gerät google.com/safesearch. Dort steht, ob der Filter festgelegt ist. Das Gerät merkt sich alte Antworten einige Minuten.</p>'); },
  log: () => hK('Was im Protokoll steht', 'Uhrzeit, Domain und Gerät, nie Inhalte oder ganze Adressen. Es verlässt diesen Server nicht, außer du trägst einen Syslog-Server ein.') + hA('Gespeichert', hP([['Tage', z(S0.protokoll_tage.length)], ['Ältester', S0.protokoll_tage.length ? new Date([...S0.protokoll_tage].sort()[0] + 'T12:00').toLocaleDateString(LOC) : 'noch keiner']])) + '<button class="btn" data-s="log" style="width:100%">Protokoll öffnen</button>',
  geraete: () => { const d = echteD(), e = d.filter(x => x.erkannt?.art); return hK('Geräte erkennen', 'Aus Hersteller, Gerätename und typischen Domains wird eine Vermutung. Was du selbst festlegst, geht immer vor.') + hA('Erkannt', hB(zaehl(e, x => GNAME[x.erkannt.art])) || '<p class="m">Noch keines.</p>') + (e.length < d.length ? `<p class="m">Bei ${zahlw(d.length - e.length, 'Gerät', 'Geräten')} fehlt noch ein Hinweis auf die Art.</p>` : ''); },
  ki: () => hK('Welche KI?', 'Am privatesten ist ein Modell auf dem eigenen Rechner, zum Beispiel mit Ollama. Dann verlässt nichts dein Netz.') + hA('Bei einem Dienst im Internet', hL(['Bezahlt wird dort nach Verbrauch, dein Konto dort zählt.', 'Lass „Namen ersetzen“ eingeschaltet.', 'Setze beim Dienst eine Ausgabengrenze.'])) + (S0.ki && S0.ki_einstellung.fragen ? '<button class="btn" data-s="ki" style="width:100%">KI etwas fragen</button>' : ''),
  zugang: () => hK('Schlüssel sicher verwenden', 'Wer einen Schlüssel hat, kommt ohne Passwort hinein.') + hA('Darauf achten', hL(['Gib jedem Programm seinen eigenen. Dann kannst du einen einzeln entfernen.', 'Nimm „Nur lesen“, solange nichts geändert werden soll.', 'Unbenutzte entfernst du am besten gleich.'])) + hA('Im Einsatz', hP([['Schlüssel', z(S0.schluessel.length)], ['Nie benutzt', z(S0.schluessel.filter(k => !zeitp(k.zuletzt)).length)]])),
  weg: () => { const e = typeof UW == 'object' && UW?.einstellungen, p = [[e?.doh_port || 443, 'Browser, iPhone, Mac'], [853, 'Android, DNS over QUIC']]; return hK('Im Router freigeben', 'Leite diese Ports auf die Adresse dieses Servers weiter, mehr nicht.') + `<div class="ab">${p.map(x => `<div class="pr"><span class="num">Port ${x[0]}</span><span>TCP${!e || e.quic ? ' und UDP' : ''}<small class="m" style="display:block">${x[1]}</small></span></div>`).join('')}</div><p class="hold">Port 53 nie freigeben. Fremde könnten den Server sonst für Angriffe missbrauchen.</p>` + (!e || e.quic ? '<p class="m">UDP macht es unterwegs schneller, besonders bei schlechtem Empfang. Ohne UDP geht alles über TCP weiter.</p>' : ''); },
  filter: () => hK('Brauchst du ihn?', 'Meist nicht. Der DNS-Schutz hält Werbung und Tracking schon auf allen Geräten auf.') + hA('Er hilft', hL(['bei Werbung, die von derselben Domain kommt wie die Seite', 'bei leeren Flächen, die gesperrte Werbung hinterlässt'])) + hA('Er hilft nicht', hL(['bei Werbung im YouTube-Video', 'in den meisten Apps auf Android'])),
  sich: () => hK('Eine gute Sicherung', 'Bewahre sie nicht nur auf diesem Server auf. Fällt er aus, ist sie sonst mit weg.') + hA('Nach dem Einspielen neu eintragen', '<p class="m">Passwörter und Schlüssel, auch den der KI. Sie sind aus Vorsicht nicht enthalten.</p>') + hA('Kommt mit', hP([['Listen', z(S0.listen.length)], ['Regeln', z(regeln.length)], ['Geräte', z(D.filter(d => !d.neu).length)], ['Gruppen', z(S0.gruppen.length)]])),
  verlauf: () => hK('Wozu der Verlauf?', 'Er zeigt, wer wann was geändert hat. Geht seit gestern etwas nicht mehr, findest du hier meist den Grund.')
};

const SHILFE = {
  log() {
    const b = zaehl(L.filter(l => l.weg == 'blockiert'), l => l.domain).slice(0, 5), g = zaehl(L, l => l.geraet && gname(l.geraet)).slice(0, 5);
    return hK('Anfrage antippen', darfRegeln() ? 'Dann siehst du, warum sie blockiert oder erlaubt wurde, und kannst sie für ein Gerät, eine Gruppe oder alle sperren oder freigeben.' : 'Dann siehst du, warum sie blockiert oder erlaubt wurde, und kannst um Freigabe bitten.') + hA('Warum blockiert', hB(zaehl(L.filter(l => l.weg == 'blockiert'), logGrund).slice(0, 5), 'var(--data)')) + hA('Hier am häufigsten blockiert', hB(b.map(x => [...x, `data-zeig="${esc(x[0])}"`]), 'var(--data)')) + hA('Wer hier am meisten fragt', hB(g.map(x => [...x, `data-zeig="${esc(x[0])}"`])));
  },
  geraete() {
    const d = echteD(), neu = d.filter(x => x.neu), ohne = d.filter(x => !x.neu && !x.g), vb = admin() ? d.filter(vorbei) : [];
    return hK('Gerät antippen', 'Du siehst, womit es beschäftigt war und welche Regeln gelten. Dort schaltest du auch den Schutz kurz aus.')
      + (admin() ? hA('Noch ohne Namen', neu.slice(0, 5).map(x => `<div class="top"><span class="cut">${esc(x.name)}</span><button class="lk" data-d="${esc(x.id)}">Benennen</button></div>`).join('') + (neu.length > 5 ? `<p class="m s">und ${neu.length - 5} weitere</p>` : '')) : '')
      + (vb.length ? hA('Gehen vermutlich am Blocker vorbei', `<p class="m">${esc(und(vb.slice(0, 5).map(x => x.name)))}. Tippe eines an, dort steht, was du tun kannst.</p>`) : '')
      + hA('Heute am aktivsten', hB(d.filter(x => x.n).sort((a, b) => b.n - a.n).slice(0, 5).map(x => [x.name, x.n, `data-d="${esc(x.id)}"`, gfarbe(x)])))
      + (admin() && ohne.length ? `<p class="m">${zahlw(ohne.length, 'Gerät hat', 'Geräte haben')} noch keine Gruppe. Mit einer Gruppe gelten Regeln für mehrere auf einmal.</p><button class="lk" data-s="gruppen">Gruppen öffnen</button>` : '');
  },
  kinder() {
    const a = S0.anfragen || [], g = darfRegeln();
    if (!g) return hK('Du brauchst mehr Zeit?', 'Tippe bei deinem Zeitkonto auf „Mehr Zeit anfragen“ und schreib kurz, wofür. Deine Eltern bekommen die Anfrage sofort.') + hA('Deine offenen Anfragen', a.map(x => `<p>${x.art == 'zeit' ? wunschText(x) : esc(x.domain)}</p>`).join(''));
    const w = a.map(x => `<div class="sf"><b>${esc(x.name)}</b><p class="m">${x.art == 'zeit' ? wunschText(x) : `Möchte ${esc(x.domain)} öffnen, auf ${esc(gname(x.geraet))}.`}</p><div class="zeile" style="margin-top:8px"><button class="btn h" data-ja="${esc(x.id)}">Erlauben</button><button class="btn" data-nein="${esc(x.id)}">Ablehnen</button></div></div>`).join('');
    return (w ? hA('Wartet auf dich', w) : hK('Keine offenen Anfragen', 'Bitten Kinder um mehr Zeit oder eine Seite, entscheidest du hier.'))
      + hA('Was sich bewährt', hL(['Einzelnes zu sperren ist meist einfacher. Alles zu sperren und Einzelnes zu erlauben ist strenger und passt für kleine Kinder.', 'Lieber ein Zeitkonto als feste Uhrzeiten. Kinder teilen es sich dann selbst ein.', 'Hausaufgaben und Messenger als Ausnahme erlauben.', 'Der Schutz gilt nur in deinem Netz. Damit er am Handy auch im Mobilfunk gilt, brauchst du den Zugang von unterwegs.']));
  },
  regeln() {
    const an = regeln.filter(r => r.an), v = darfRegeln() ? regelVorlagen() : [];
    return (darfRegeln() ? hK('Regel antippen', 'Dann änderst du sie. Für einzelne Dienste geht es unter „Dienste“ schneller.') : hK('Deine Regeln', 'Ändern können sie Admins und Eltern.'))
      + hA('Häufig gebraucht', v.map((x, i) => `<button class="hvor" data-m="rvorl" data-w="${i}">${I('plus')}<span>${esc(x[0])}</span></button>`).join(''))
      + hA('Im Überblick', hP([['Eingeschaltet', z(an.length)], ['Zu Zeiten', z(an.filter(zeitweise).length)], ['Ausgeschaltet', z(regeln.length - an.length)]]));
  },
  listen() {
    const g = heuteGrund(), da = S0.listen.filter(l => l.an), n = l => g.find(x => x[0] == l.name)?.[1] || 0, l = da.map(x => [x.name, n(x), `data-lz="${esc(x.id)}"`, lf(x.id)[1]]).sort((a, b) => b[1] - a[1]), leer = l.filter(x => !x[1]);
    return hK('Welche Liste bringt etwas?', 'Steht eine Domain auf mehreren Listen, zählt nur eine davon.') + hA('Heute blockiert', hB(l.filter(x => x[1]).slice(0, 8)) || '<p class="m">Heute noch nichts.</p>')
      + (leer.length && l.length > leer.length ? hA('Heute ohne Treffer', `<p class="m">${esc(und(leer.slice(0, 6).map(x => x[0])))}${leer.length > 6 ? ` und ${leer.length - 6} weitere` : ''}. Listen gegen Betrug und Schadsoftware dürfen leer ausgehen, sie sind für den Ernstfall.</p>`) : '')
      + hA('Etwas lädt nicht mehr?', '<p class="m" style="margin-bottom:9px">Je strenger die Listen, desto eher fehlt einmal etwas.</p><button class="btn" data-m="probe" data-w="" style="width:100%">Seite geht nicht</button>');
  },
  ki: () => kiRand(),
  aufl() {
    const w = heuteWege(), l = [['Zwischenspeicher', w[1], '', 'var(--c1)'], ['Selbst aufgelöst', w[2], '', 'var(--c2)'], ['Über Anbieter', w[3] + w[4], '', 'var(--c3)']].filter(x => x[1]);
    return hK('Woher die Antworten kommen', 'Heute, ohne blockierte Domains.') + (l.length ? `<div class="ab">${hB(l)}</div>` : '')
      + (S0.aufloesung.modus == 'selbst' ? '' : hA('Welche Verschlüsselung?', `<dl class="hdl"><dt>TLS</dt><dd>Bewährt und überall verfügbar. Gut als Standard.</dd><dt>QUIC</dt><dd>Schneller, wenn die Leitung Pakete verliert.</dd><dt>HTTPS</dt><dd>Sieht aus wie normales Surfen. Hilft, wenn ein Netz Port 853 sperrt.</dd><dt>HTTP/3</dt><dd>HTTPS auf Basis von QUIC.</dd></dl><p class="m" style="margin-top:10px">Kommen QUIC oder HTTP/3 nicht durch, geht es von selbst über TLS oder HTTPS weiter. Unverschlüsselt wird es dadurch nie.</p>`));
  },
  netz() {
    const d = echteD(), l = S0.netze.map(n => [n.name, d.filter(x => x.netz == n.id).length]), r = d.filter(x => !x.netz).length; if (r) l.push(['Keinem Netz zugeordnet', r, '', 'var(--grau)']);
    const e = typeof HA == 'object' && HA?.gemeinsam?.einstellungen, ip = e?.an ? [e.adresse, e.adresse6].filter(Boolean) : gefunden().map(n => n.ip);
    return hK('Geräte je Netz', 'Mit eigenen Netzen gelten Regeln zum Beispiel nur im Gäste-WLAN.') + (S0.netze.length ? `<div class="ab">${hB(l)}</div>` : '') + hA('Gehört in den Router', ip.length ? '<p class="m">Als DNS-Server, damit alle Geräte hier nachfragen.</p>' + [...new Set(ip)].map(x => kopBox(x, 'Adresse für den Router')).join('') : '')
      + hA('Wann DHCP hier sinnvoll ist', '<p class="m">Wenn dein Router keinen anderen DNS-Server verteilen kann oder du alle Gerätenamen sehen willst. Sonst lass es beim Router.</p>');
  },
  benutzer() {
    const o = S0.benutzer.filter(b => b.rolle == 'admin' && !b.einmalcode);
    return hK('Wer bekommt welche Rolle?', 'Gib jedem nur, was er braucht. Ändern kannst du es jederzeit.') + hA('Vorschlag für eine Familie', hP([['Du', 'Admin'], ['Partner', 'Eltern'], ['Kinder', 'Mitglied'], ['Besuch', 'Gast']]))
      + (o.length ? hA('Besser absichern', `<p class="m">${esc(und(o.map(b => b.name)))} ${o.length == 1 ? 'meldet' : 'melden'} sich nur mit Passwort an. Ein Einmalcode vom Handy schützt, falls es bekannt wird. Einrichten kann ihn jeder selbst oben rechts im eigenen Konto.</p>`) : '');
  },
  server() {
    const e = HA?.gemeinsam?.einstellungen;
    if (!HA?.gekoppelt) return hK('Wozu ein zweiter Server?', 'Fällt der einzige DNS-Server aus, lädt im ganzen Haus keine Seite mehr. Mit einem zweiten merkt es niemand.') + hA('Was du brauchst', hL(['ein zweites Gerät, das immer läuft, zum Beispiel ein Raspberry Pi oder einen anderen Proxmox-Rechner', 'eine freie Adresse, die der Router nicht selbst vergibt']));
    return (e?.an ? hK('Gehört in den Router', 'Nur diese Adresse, nicht die der einzelnen Server. Sie funktioniert, solange einer von beiden läuft.') + [e.adresse, e.adresse6].filter(Boolean).map(x => kopBox(x, 'Gemeinsame Adresse')).join('') : hK('Es fehlt noch ein Schritt', 'Lege links die gemeinsame Adresse fest. Erst dann springt der andere Server von selbst ein.'))
      + `<div style="height:14px"></div>` + hA('Wenn der Hauptserver ausfällt', '<p class="m">Der Nebenserver beantwortet nach wenigen Sekunden alle Anfragen. Einstellungen änderst du erst wieder, wenn der Hauptserver läuft.</p>') + hA('Beim Aktualisieren', '<p class="m">Zuerst den Nebenserver, dann den Hauptserver. So bleibt das Netz die ganze Zeit erreichbar.</p>');
  },
  einst: () => EHILFE[einT]?.() || ''
};
const seitenHilfe = () => seite != 'start' && SHILFE[seite]?.() || steht();
