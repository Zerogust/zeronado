'use strict';
// Kinderschutz: Zeitkonten, Vorlagen nach Alter, Hausaufgabenzeit und die
// Einstellungen der Anfrageseite. Wird zwischen app.js und mehr.js geladen,
// deshalb stehen Bausteine aus mehr.js hier nur innerhalb von Funktionen.
// Der Entwurf eines Zeitkontos liegt in entw. So funktionieren die Auswahl der
// Dienste (dienstWahl, data-ek) und der Ziele (werWahl mit data-ew) wie bei Regeln.

let kZiel = '', kReihe = Promise.resolve();
const kOffen = new Set(); // aufgeklappte Teile überstehen das Neuzeichnen
const KTAGE = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'], KUMG = ['VPN und Privatsphäre', 'Proxy und Tor', 'Fremdes DNS'], KVS = ['Streaming', 'Spiele'];
const KCODES = [
  ['G1', 'Das Internet ist für dieses Gerät gesperrt', 'Wähle das Gerät unter „Einstellen für“ und erlaube das Internet wieder.'],
  ['G2', 'Internet-Pause', 'Sie endet von selbst, du kannst sie auch vorher beenden.'],
  ['Z1', 'Die Zeit ist aufgebraucht', 'Gib beim Zeitkonto mehr Zeit für heute.'],
  ['Z2', 'Außerhalb der erlaubten Uhrzeit', 'Ändere die Uhrzeit im Zeitkonto.'],
  ['Z3', 'Das Kontingent der Woche oder des Monats ist aufgebraucht', 'Gib mehr Zeit für heute, sie zählt nicht aufs Kontingent. Oder erhöhe es im Zeitkonto.'],
  ['K1', 'Nur erlaubte Seiten sind offen', 'Erlaube die Seite oder stell den Jugendfilter auf „Alles offen“.'],
  ['K2', 'Es ist Hausaufgabenzeit', 'Sie endet von selbst, du kannst sie auch vorher beenden.'],
  ['R1', 'Eine eigene Regel sperrt die Seite', 'Ändere die Regel unter „Regeln“.'],
  ['L1', 'Die Seite steht auf einer Blockliste', 'Gib sie frei, wenn du ihr vertraust.'],
  ['L2', 'Die Seite leitet zu einer Adresse weiter, die auf einer Blockliste steht', 'Gib die gesperrte Seite frei, wenn du ihr vertraust.'],
  ['B1', 'Betrugsschutz: Die Seite sieht nach Betrug aus', 'Gib sie nur frei, wenn du die Adresse selbst kennst.'],
  ['H1', 'Heimnetz-Schutz: Eine Seite aus dem Internet zeigt auf ein Gerät im Heimnetz', 'Gib sie nur frei, wenn du den Dienst selbst eingerichtet hast.']
];
// [Schultage, Wochenende] mit Minuten, von und bis
const KALTER = {
  a6: { name: 'Bis 6 Jahre', block: ['Social Media', 'Messenger', 'Dating', 'Glücksspiel', 'Pornografie', 'Foren', 'KI', ...KUMG], lernen: true, nur: true, zeiten: [['Internet', [], [30, '08:00', '18:00'], [45, '08:00', '18:00']]] },
  a11: { name: '7 bis 11 Jahre', block: ['Social Media', 'Dating', 'Glücksspiel', 'Pornografie', 'Foren', ...KUMG], zeiten: [['Internet', [], [60, '13:00', '19:00'], [120, '09:00', '20:00']], ['Videos und Spiele', KVS, [45, '', ''], [90, '', '']]] },
  a15: { name: '12 bis 15 Jahre', block: ['Dating', 'Glücksspiel', 'Pornografie', ...KUMG], zeiten: [['Internet', [], [150, '13:00', '21:00'], [240, '09:00', '22:00']], ['Videos und Spiele', KVS, [90, '', ''], [150, '', '']]] },
  a16: { name: 'Ab 16 Jahre', block: ['Dating', 'Glücksspiel', 'Pornografie'], zeiten: [] }
};
const KALLE = [...new Set(Object.values(KALTER).flatMap(a => a.block))];

const kInfo = n => S0.kinder?.[n] || [];
const kDauer = m => { m = Math.round(m); const h = Math.floor(m / 60), r = m % 60; return m < 0 ? 'ohne Grenze' : h ? h + ' Std.' + (r ? ' ' + r + ' Min.' : '') : r + ' Min.'; };
const kGleich = (a, b) => a.length == b.length && a.every(x => b.includes(x));
// Das erste Zeitfenster steht in von und bis, die übrigen in weitere.
const kFenster = t => [...(t.von || t.bis ? [{ von: t.von, bis: t.bis }] : []), ...(t.weitere || [])].map(f => ({ von: f.von || '', bis: f.bis || '' })).sort((a, b) => a.von < b.von ? -1 : a.von > b.von ? 1 : 0);
const kTag = (minuten, l, sperr) => { const [a, ...rest] = kFenster({ weitere: l }); return { minuten, von: a?.von || '', bis: a?.bis || '', ...(rest.length ? { weitere: rest } : {}), ...(sperr && l.length ? { sperrzeit: true } : {}) }; };
// Aus gesperrten Zeiten werden erlaubte und umgekehrt. Der Server kennt nur erlaubte.
// zusammen: Was über Mitternacht reicht, wird ein Zeitfenster, zum Beispiel 20:00 bis 07:00.
const kUmkehr = (l, zusammen) => {
  const m = (t, leer) => t ? t.split(':')[0] * 60 + +t.split(':')[1] : leer, t = n => String(Math.floor(n / 60)).padStart(2, '0') + ':' + String(n % 60).padStart(2, '0');
  const zu = l.flatMap(f => { const a = m(f.von, 0), b = m(f.bis, 1440); return a < b ? [[a, b]] : [[a, 1440], [0, b]]; }).filter(x => x[0] < x[1]).sort((a, b) => a[0] - b[0]), aus = [];
  let p = 0; for (const [a, b] of [...zu, [1440, 1440]]) { if (a > p) aus.push({ von: p ? t(p) : '', bis: a < 1440 ? t(a) : '' }); p = Math.max(p, b); }
  if (zusammen && aus.length > 1 && !aus[0].von && !aus.at(-1).bis) aus.push({ von: aus.pop().von, bis: aus.shift().bis });
  return aus;
};
const kTagGl = (a, b) => a.minuten == b.minuten && !a.sperrzeit == !b.sperrzeit && JSON.stringify(kFenster(a)) == JSON.stringify(kFenster(b));
const kPunkt = s => s.replace(/\.?$/, '.');
const kTagText = t => t.minuten == 0 ? 'gesperrt' : kDauer(t.minuten) + (kFenster(t).length ? ', ' + (t.sperrzeit ? 'gesperrt ' : '') + und((t.sperrzeit ? kUmkehr(kFenster(t), true) : kFenster(t)).map(f => f.von && f.bis ? `${f.von} bis ${f.bis}` : f.von ? `ab ${f.von}` : `bis ${f.bis}`)) + ' Uhr' : '');
const kZweiteilig = t => t.slice(1, 5).every(x => kTagGl(x, t[0])) && kTagGl(t[5], t[6]);
const kTageText = t => !kZweiteilig(t) ? [...Map.groupBy(t.keys(), i => kTagText(t[i]))].map(([x, l]) => und(l.map(i => KTAGE[i].slice(0, 2))) + ' ' + x).join('; ') : kTagGl(t[0], t[5]) ? 'Jeden Tag ' + kTagText(t[0]) : kPunkt('Schultage ' + kTagText(t[0])) + ' Wochenende ' + kTagText(t[5]);
const kExtra = z => [z.zeitraum ? `Höchstens ${kDauer(z.gesamt)} ${z.zeitraum == 'monat' ? 'im Monat' : 'in der Woche'}.` : '', z.mitnehmen ? kPunkt(`Übrige Zeit geht in den nächsten Tag mit, höchstens ${kDauer(z.mitnehmen)}`) : ''].filter(Boolean).join(' ');
const kRegelText = z => (kPunkt(kTageText(z.tage)) + ' ' + kExtra(z)).trim();
const kAusn = z => [...(z.ausnahmen || []), ...(z.ausnahme_dienste || [])];
const kWas = z => { const l = [...z.kategorien, ...z.dienste]; return !l.length ? 'Ganzes Internet' + (kAusn(z).length ? ' außer ' + und(kAusn(z)) : '') : l.length > 4 ? l.slice(0, 3).join(', ') + ' und ' + (l.length - 3) + ' weitere' : und(l); };
const kBild = z => { const k = z.kategorien[0] || S0.dienste?.find(d => d.name == z.dienste[0])?.kategorie; return k ? [KATS[k] || 'clock', kf(k)] : z.dienste.length ? ['clock', 'var(--c2)'] : ['globe', 'var(--c1)']; };
const kFuer = z => und([...z.fuer.map(wname), ...(z.andere ? ['weitere'] : [])]);
const kRoh = z => ({ id: z.id, name: z.name, fuer: z.fuer, kategorien: z.kategorien, dienste: z.dienste, ausnahmen: z.ausnahmen, ausnahme_dienste: z.ausnahme_dienste || [], gemeinsam: z.gemeinsam, zeitraum: z.zeitraum || '', gesamt: z.gesamt || 0, mitnehmen: z.mitnehmen || 0, seit: z.seit || '', an: z.an, tage: z.tage.map(t => kTag(t.minuten, kFenster(t), t.sperrzeit)) });
// Über welches Ziel etwas gilt: das Ziel selbst, seine Gruppe, sein Netz oder alle
const kGilt = (liste, ziel) => kette(ziel).find(w => liste.includes(w)) || '';
// Was in der Hausaufgabenzeit geht. Ohne Festlegung sind nur Lernseiten offen.
const kLernAlle = g => [...(g?.kategorien || []), ...(g?.dienste || [])];
const kLern = ziel => { for (const w of kette(ziel)) { const l = kInfo('lern_wahl').find(x => x.ziel == w); if (l) return l; } return { ziel: '', sperren: false }; };
const kLernText = ziel => {
  const l = kLern(ziel), zu = kLernAlle(l.zu), offen = kLernAlle(l.offen);
  return l.sperren ? zu.length ? `Gesperrt: ${und(zu)}. Alles andere bleibt offen.` : 'Es ist nichts zum Sperren ausgewählt.' : offen.length ? `Offen sind nur Lernseiten, erlaubte Seiten und: ${und(offen)}.` : 'Offen sind nur Lernseiten und erlaubte Seiten.';
};
// Laufen mehrere, gilt wie im Server die längste.
const kFrist = (art, ziel) => { const k = kette(ziel); return kInfo(art).filter(x => laeuft(x.bis) && k.includes(x.ziel)).sort((a, b) => laeuft(b.bis) - laeuft(a.bis))[0]; };
// Der Server nennt das Konto im Grund mit, auf der Karte steht es schon.
const kGrund = (z, s) => gross((s.grund || KCODES.find(c => c[0] == s.code)?.[1] || '').replace('Zeit: ' + z.name + ', ', ''));
const kStand = d => kInfo('zeiten').filter(z => z.an).flatMap(z => (z.stand || []).filter(s => s.geraet == d.id || s.geraet == '*' && stufe(z.fuer, d) >= 0).map(s => [z, s]));
const kWunsch = (z, s) => (S0.anfragen || []).find(a => a.art == 'zeit' && a.konto == z.id && (s.geraet == '*' || a.geraet == s.geraet));
const kZiele = () => [...S0.gruppen.map(g => ['g:' + g.id, 'Gruppe ' + g.name]), ...D.filter(d => !d.neu && !SELBST(d)).map(d => ['d:' + d.id, d.name])];
function kNeuZeichnen() { const s = $('#seite'), t = s.scrollTop, f = fokus(); rand(); s.scrollTop = t; if (f) $(f)?.focus({ preventScroll: true }); }

// Restzeit in Worten und als Balken
// Begrenzt heute das Kontingent und nicht der Tag, wäre „von 9 Std.“ irreführend.
const kKnapp = s => s.gesamt_rest >= 0 && s.erlaubt >= 0 && s.rest >= s.gesamt_rest;
const kZusatz = (z, s) => [s.gesamt_rest >= 0 ? `${z.zeitraum == 'monat' ? 'Diesen Monat' : 'Diese Woche'} noch ${kDauer(s.gesamt_rest)} von ${kDauer(z.gesamt)}` : '', s.angespart > 0 && s.gesamt_rest != 0 ? kDauer(s.angespart) + ' angespart' : ''].filter(Boolean).join(', ');
const kRest = s => s.erlaubt < 0 && s.code == 'Z2' ? 'Gerade nicht erlaubt' : s.erlaubt < 0 ? 'Ohne Grenze' : s.erlaubt == 0 && s.code != 'Z3' ? 'Heute gesperrt' : s.rest <= 0 ? 'Aufgebraucht' : 'Noch ' + kDauer(s.rest);
const kFarbe = (z, s) => s.erlaubt >= 0 && s.rest <= 0 ? 'var(--bad)' : s.erlaubt > 0 && s.rest <= 15 ? 'var(--warn)' : kBild(z)[1];
const kBalken = (z, s) => s.erlaubt < 0 ? '' : `<span class="bar"><i style="width:${s.erlaubt ? Math.min(100, s.genutzt / s.erlaubt * 100) : 100}%;background:${kFarbe(z, s)}"></i></span>`;
const kVerlauf = (z, s) => {
  const v = s.verlauf || [], max = Math.max(1, ...v), tag = i => { const t = new Date(); t.setDate(t.getDate() - 6 + i); return t; };
  const lang = i => (i == 6 ? 'Heute' : tag(i).toLocaleDateString(LOC, { weekday: 'long' })) + ' ' + kDauer(v[i]);
  return v.length != 7 ? '' : `<div class="kvl" role="img" aria-label="Genutzt in den letzten 7 Tagen: ${v.map((_, i) => lang(i)).join(', ')}" style="--f:${kBild(z)[1]}">${v.map((n, i) => `<span class="${i == 6 ? 'h' : ''}" title="${lang(i)}"><b><i style="height:${n ? Math.max(6, n / max * 100) : 0}%"></i></b><small>${i == 6 ? 'Heute' : tag(i).toLocaleDateString(LOC, { weekday: 'short' }).slice(0, 2)}</small></span>`).join('')}</div>`;
};
const kZeile = (z, s) => {
  const d = ger(s.geraet), alle = s.geraet == '*', wer = alle ? 'Alle zusammen' : s.name || gname(s.geraet), id = z.id + '|' + s.geraet, w = kWunsch(z, s), frei = s.erlaubt < 0 && s.code != 'Z2';
  const plus = (m, t) => `<button data-m="k_plus" data-w="${esc(id)}|${m}">${t}</button>`;
  const kn = !darfRegeln() ? w ? `<p class="m s">Du hast ${kDauer(w.minuten)} mehr angefragt. Die Antwort steht noch aus.</p>` : frei ? '' : `<button class="btn" data-m="k_frag" data-w="${esc(id)}">Mehr Zeit anfragen</button>`
    : !z.aenderbar || frei && !s.bonus ? '' : `<div class="ch" role="group" aria-label="Zeit für ${esc(wer)}">${frei ? '' : plus(15, '+15 Min.') + plus(30, '+30 Min.') + plus(60, '+60 Min.') + plus(1440, 'Heute ohne Grenze')}${s.bonus ? `<button data-m="k_zurueck" data-w="${esc(id)}">Bonus zurücknehmen</button>` : ''}</div>`;
  return `<div class="kst"><div class="kst1"><span class="nm">${FI(alle ? 'leute' : d?.sy || 'laptop', alle ? 'var(--c1)' : gfarbe(d))}<b class="cut">${esc(wer)}</b></span><div class="krest" style="--f:${kFarbe(z, s)}">${kRest(s)}</div><p class="m s num">${kKnapp(s) ? 'Heute ' : ''}${kDauer(s.genutzt)} ${s.erlaubt > 0 && !kKnapp(s) ? 'von ' + kDauer(s.erlaubt) + ' ' : ''}genutzt${s.bonus >= 1440 ? '' : s.bonus > 0 ? (kKnapp(s) ? ', dazu ' : ', darin ') + kDauer(s.bonus) + ' Bonus' : s.bonus < 0 ? ', ' + kDauer(-s.bonus) + ' abgezogen' : ''}</p>${kZusatz(z, s) ? `<p class="m s num">${kZusatz(z, s)}</p>` : ''}${kBalken(z, s)}${s.code ? `<p class="kgr1">${I('stop')}<span>${esc(kGrund(z, s))} <span class="m">(${esc(s.code)})</span></span></p>${s.code == 'Z2' && z.aenderbar && darfRegeln() ? '<p class="m s">Mehr Zeit öffnet hier sofort, auch außerhalb der Uhrzeit.</p>' : ''}` : ''}</div>${kVerlauf(z, s)}${kn ? `<div class="kst2">${kn}</div>` : ''}</div>`;
};
const kKarte = z => `<section class="gkarte kkarte ${wahl == 'z:' + z.id ? 'on' : ''} ${z.an ? '' : 'kaus'}"><div class="kkopf">${FT(...kBild(z))}<div><h2>${esc(z.name)}</h2><span class="m s">${esc(kWas(z))}${darfRegeln() ? ', ' + esc(kFuer(z)) : ''}<br>${esc(kTageText(z.tage))}${kExtra(z) ? '<br>' + esc(kExtra(z)) : ''}</span></div>${z.aenderbar && darfRegeln() ? `<span class="kkn"><button class="btn" data-m="k_auf" data-w="${esc(z.id)}" aria-label="${esc(z.name)} ändern">Ändern</button>${sw(z.an, 'k_an', z.id, z.name + ' eingeschaltet')}</span>` : ''}</div>${!z.an ? '<p class="m s" style="margin-top:10px">Ausgeschaltet, es gilt gerade keine Grenze.</p>' : (z.stand || []).map(s => kZeile(z, s)).join('') || '<p class="m s" style="margin-top:10px">Gerade für kein Gerät. Entweder ist noch keines benannt oder ein genaueres Zeitkonto geht vor.</p>'}</section>`;

// Einstellungen für eine Gruppe oder ein Gerät
const kSchalt = (feld, t, x) => {
  const w = kGilt(kInfo(feld), kZiel), fremd = w && w != kZiel;
  return ez(t, x, fremd ? `<span class="an1">${I('ok')}Gilt für ${esc(wname(w))}</span>` : sw(!!w, 'k_schalt', feld, t));
};
const kFristZeile = (art, titel, leer, offen, l, ziel = kZiel, sicher = '') => {
  // Die Pause für alle hat bei Admins eine eigene Zeile, dort steht auch ihr Knopf.
  const h = kFrist(art, ziel), darf = h && (/^[gd]:/.test(h.ziel) || admin() && (art != 'ruhe' || h.ziel != 'alle' || ziel == 'alle'));
  return ez(titel, h ? `Läuft${h.ziel == ziel ? '' : ' für ' + esc(wname(h.ziel))} bis ${uhr(laeuft(h.bis))} Uhr, noch ${kPunkt(kDauer(Math.ceil((laeuft(h.bis) - Date.now()) / 6e4)))} ${offen}` : leer, h ? darf ? `<button class="btn" data-m="k_frist" data-w="${art}|0|${esc(h.ziel)}">Beenden</button>` : '' : `<div class="ch">${l.map(m => `<button data-m="k_frist" data-w="${art}|${m}|${esc(ziel)}"${sicher && ` data-sicher="${sicher}"`}>${m} Min.</button>`).join('')}</div>`, 'data-breit');
};
// Jugendfilter: entweder alles offen und Gewähltes zu oder alles zu und Gewähltes offen
const kFilterKat = nur => [...new Set([...(S0.kategorien || []), ...(nur ? ['Lernen'] : [])])].filter(k => !KUMG.includes(k) && k != 'Werbung und Tracking');
const kFilterTeil = () => {
  const w = kGilt(kInfo('nur_erlaubt'), kZiel), fremd = w && w != kZiel, nur = !!w, kt = kette(kZiel);
  const chip = k => {
    const an = wirkt(kZiel, k).b != nur, n = an ? 0 : S0.dienste.filter(d => d.kategorie == k && wirkt(kZiel, k, d.name).b != nur).length;
    return `<button data-m="k_fchip" data-w="${esc(k)}" aria-pressed="${an}" class="${nur ? 'kgut' : 'krot'}">${FI(KATS[k] || 'globe', kf(k))}${esc(k)}${n ? ` <small class="m">${zahlw(n, 'Dienst', 'Dienste')}</small>` : !an && !nur && regeln.some(r => r.an && r.tat == 'b' && zeitweise(r) && r.kat.includes(k) && r.wer.some(x => kt.includes(x))) ? ' <small class="m">zeitweise</small>' : ''}</button>`;
  };
  const l = regeln.filter(r => r.an && (r.tat == 'e') == nur && (r.art == 'dom' || r.dienst.length) && r.wer.some(x => kt.includes(x)));
  return `<div class="kfil"><b>Jugendfilter</b><p class="m s">${nur ? 'Alles ist zu. Tippe an, was offen sein soll. Gut für kleine Kinder.' : 'Alles ist offen. Tippe an, was gesperrt sein soll.'}</p>
<div class="ch" role="group" aria-label="Jugendfilter">${[['', 'Alles offen, Ausgewähltes sperren'], ['1', 'Alles zu, Ausgewähltes erlauben']].map(x => `<button data-m="k_filt" data-w="${x[0]}" aria-pressed="${nur == !!x[0]}" ${fremd ? 'disabled' : ''}>${x[1]}</button>`).join('')}</div>${fremd ? `<p class="m s">Festgelegt für ${esc(wname(w))}.</p>` : ''}
<div class="kerl"><h3>${nur ? 'Grün ist offen' : 'Rot ist gesperrt'}</h3><div class="ch">${kFilterKat(nur).map(chip).join('') || '<span class="m">Die Kategorien werden gerade geladen.</span>'}</div>${l.length ? `<h4>${nur ? 'Einzeln erlaubt' : 'Einzeln gesperrt'}</h4>${regelKlein(l, '')}` : ''}
<div class="klk"><button class="lk" data-m="dfuer" data-w="${esc(kZiel)}">Einzelne Dienste auswählen</button><button class="lk" data-m="k_seite" data-w="${nur ? 'e' : 'b'}">${nur ? 'Seite erlauben' : 'Seite sperren'}</button></div></div></div>`;
};
const kZielTeil = () => {
  const zl = kZiele(); if (!zl.length) return '<div class="ein"><h2>Einstellen</h2><p class="m">Lege zuerst eine Gruppe an oder gib einem Gerät einen Namen.</p></div>';
  if (!zl.some(x => x[0] == kZiel)) kZiel = (zl.find(x => x[0] == 'g:kinder') || zl.find(x => /^Gruppe Kind/i.test(x[1])) || zl[0])[0];
  const id = kZiel.slice(2), d = kZiel[0] == 'd' && ger(id), l = d ? [d] : D.filter(x => x.g == id && !x.neu && !SELBST(x));
  const ul = KUMG.map(k => ({ k, ...wirkt(kZiel, k) })), uz = ul.filter(x => x.b), ub = uz.length == ul.length, us = [...new Set(uz.filter(x => x.s != kZiel).map(x => wname(x.s)))];
  const sperr = l.length ? `<div class="ch">${l.map(x => `<button data-gs="${esc(x.id)}" aria-pressed="${!!x.gesperrt}" class="${x.gesperrt ? 'krot' : ''}">${x.gesperrt ? I('stop') : FI(x.sy, gfarbe(x))}${d ? x.gesperrt ? 'Gesperrt, wieder erlauben' : 'Jetzt sperren' : esc(x.name)}</button>`).join('')}</div>` : '<span class="m s">Noch kein Gerät</span>';
  const lernK = `<br><button class="lk" data-m="k_lern" data-w="${esc(kZiel)}">Auswählen, was gesperrt oder offen ist</button>`;
  return `<div class="ein"><div class="kzk"><h2>Einstellen für</h2><select class="feld" id="kziel" aria-label="Gruppe oder Gerät">${optl(zl, kZiel)}</select></div>
<h3 class="ktit">Jetzt gleich</h3>
${ez('Internet sofort sperren', d ? 'Sperrt dieses Gerät, bis du es wieder erlaubst.' : 'Tippe ein Gerät an. Es bleibt gesperrt, bis du es wieder erlaubst.', sperr, 'data-breit')}
${S0.kinder?.ruhe ? kFristZeile('ruhe', 'Internet-Pause', 'Das Internet ist kurz aus, zum Beispiel beim Essen. Danach geht es von selbst weiter.', 'Das Internet ist so lange aus.', [15, 30, 60]) + (admin() ? kFristZeile('ruhe', 'Internet-Pause für alle', 'Trifft jedes Gerät im Netz, auch Fernseher und deine eigenen Geräte.', 'Auch Fernseher und deine eigenen Geräte sind so lange offline.', [15, 30, 60], 'alle', 'Wirklich alle?') : '') : ''}${kFristZeile('lernen', 'Hausaufgabenzeit', `${esc(kLernText(kZiel))} Danach gilt von selbst wieder alles wie vorher.${lernK}`, esc(kLernText(kZiel)) + lernK, [30, 60, 90])}
<h3 class="ktit">Dauerhaft</h3>
${ez('Vorlage nach Alter', 'Ein guter Anfang. Du siehst zuerst, was sie einstellt.', `<div class="ch">${Object.entries(KALTER).map(([k, a]) => `<button data-m="k_vorl" data-w="${k}" aria-pressed="${wahl == 'v:' + k}">${a.name}</button>`).join('')}</div>`, 'data-breit')}
${kFilterTeil()}
${kSchalt('safesearch', 'Jugendfreie Suche', 'Google, Bing, DuckDuckGo und Brave zeigen nur jugendfreie Treffer.')}
${ez('Umgehung sperren', 'Sperrt bekannte VPN-Dienste, Proxys und fremde DNS-Anbieter. Unbekannte können trotzdem durchkommen.' + (uz.length && !ub ? ' Bisher gesperrt: ' + esc(und(uz.map(x => x.k))) + '.' : '') + (us.length ? ' Gilt über ' + esc(und(us)) + '.' : '') + `<br><button class="lk" data-m="dfuer" data-w="${esc(kZiel)}">Einzelne Anbieter auswählen</button>`, sw(ub, 'k_umg', '', 'Umgehung sperren'))}</div>`;
};

// Anfrageseite, Fehlercodes und was der Schutz nicht kann
const kCodes = () => `<details data-kauf="codes" ${kOffen.has('codes') ? 'open' : ''}><summary>Was die Fehlercodes bedeuten</summary><div class="kco">${KCODES.map(c => `<div><b class="num">${c[0]}</b><span>${c[1]}${darfRegeln() ? `<small>${c[2]}</small>` : ''}</span></div>`).join('')}</div></details>`;
const kSeiteTeil = () => {
  const e = admin() ? E0().seite : null, url = S0.kinder?.seite_url;
  const adr = url ? `<h3 style="margin-top:16px">Adresse der Seite</h3>${kopBox(url, 'Adresse der Anfrageseite')}<p class="m s">Speichere sie ${darfRegeln() ? 'auf den Geräten der Kinder ' : ''}als Lesezeichen.</p>` : '';
  if (!e && !url) return `<div class="ein" style="padding-top:0"><h2>Fehlercodes</h2>${kCodes()}</div>`;
  return `<div class="ein" style="padding-top:0"><h2>Anfrageseite</h2><p class="m ksei">${darfRegeln() ? 'Dort sehen Kinder ohne Anmeldung, wie viel Zeit bleibt und warum etwas gesperrt ist. Sie können um Freigabe oder mehr Zeit bitten. Die Anfrage erscheint dann unter „Steht an“.' : 'Dort siehst du ohne Anmeldung, wie viel Zeit dir bleibt und warum etwas gesperrt ist. Du kannst auch um Freigabe bitten.'}</p>
${e ? `${S0.seite_fehler ? `<p class="hold" role="alert" style="margin-top:10px">${esc(S0.seite_fehler)}</p>` : ''}${schalter('seite.an', 'Anfrageseite einschalten', 'Erreichbar nur aus deinem eigenen Netz.')}${e.an ? auf('kseite', 'Name, Adresse und Umleitung', `${eingabe('seite.name', 'Name der Seite', 'Unter diesem Namen öffnest du sie im Browser. Er braucht einen Punkt.', 'internet.home')}${eingabe('seite.adresse', 'IPv4-Adresse dieses Servers', 'Freiwillig. Leer lassen, dann wird sie selbst ermittelt.', '192.168.1.2')}${schalter('seite.umleiten', 'Gesperrte Seiten dorthin umleiten', 'Klappt nur bei Seiten ohne Verschlüsselung. Fast alle Seiten nutzen HTTPS, dort zeigt der Browser nur einen Verbindungsfehler. Dann hilft die Adresse der Seite.')}`) : ''}` : ''}${!e || e.an ? adr : ''}${kCodes()}</div>`;
};
const kGrenzen = () => `<div class="ein" style="padding-top:0">${auf('kgut', 'Was der Schutz nicht kann', `<ul class="kgw"><li>Die genutzte Zeit ist geschätzt. Der Server sieht nur, wann ein Gerät Seiten anfragt, nicht wie lange jemand davor sitzt.</li><li>Ein laufendes Video oder Spiel kann nach Ablauf der Zeit noch kurz weiterlaufen.</li><li>Bei verschlüsselten Seiten (HTTPS) zeigt der Browser nur einen Verbindungsfehler statt einer Erklärung.</li>${darfRegeln() ? '<li>Über Mobilfunk oder ein VPN lässt sich der Schutz umgehen. Für Handys unterwegs brauchst du zusätzlich den Jugendschutz des Handys.</li>' : ''}</ul>`)}</div>`;

Object.assign(S, {
  kinder() {
    const chef = darfRegeln(), l = kInfo('zeiten').filter(z => chef || z.an);
    const karten = l.length ? `<div class="liste">${l.map(kKarte).join('')}</div>` : `<p class="leg0">${chef ? 'Noch kein Zeitkonto. Lege fest, wie lange das Internet oder zum Beispiel Videos am Tag offen sind, oder nimm unten eine Vorlage.' : 'Für deine Geräte gilt gerade keine Zeitgrenze.'}</p>`;
    if (chef) return `<div class="titel"><h1>Kinderschutz</h1><button class="btn h" data-m="k_neu">Neues Zeitkonto</button></div>${admin() ? neuBanner() : ''}${S0.anfragen?.length ? `<div class="nurklein">${steht()}</div>` : ''}${karten}${kZielTeil()}${kSeiteTeil()}${kGrenzen()}`;
    const jetzt = D.flatMap(d => {
      const r = kFrist('ruhe', 'd:' + d.id), h = kFrist('lernen', 'd:' + d.id), x = (t, y) => [ez(esc(d.name), y, FT(t, t == 'stop' ? 'var(--bad)' : kf('Lernen')))];
      return d.gesperrt ? x('stop', 'Das Internet ist gerade gesperrt.') : r ? x('stop', `Internet-Pause bis ${uhr(laeuft(r.bis))} Uhr.`) : h ? x('schule', `Hausaufgabenzeit bis ${uhr(laeuft(h.bis))} Uhr. ${esc(kLernText('d:' + d.id))}`) : kGilt(kInfo('nur_erlaubt'), 'd:' + d.id) ? x('ok', 'Nur erlaubte Seiten sind offen.') : [];
    });
    return `<div class="titel"><h1>Meine Zeit</h1></div>${karten}${jetzt.length ? `<div class="ein"><h2>Gilt gerade</h2>${jetzt.join('')}</div>` : '<div style="height:26px"></div>'}${kSeiteTeil()}${kGrenzen()}`;
  }
});

// Rechte Spalte
function kinderRand() {
  if (seite != 'kinder') return undefined;
  if (wahl?.startsWith?.('z:') && entw?.tage) return entw.aend ? kForm() : seitenHilfe();
  if (wahl?.startsWith?.('l:') && entw?.lern && darfRegeln()) return kLernForm();
  if (wahl?.startsWith?.('v:') && darfRegeln()) return kVorschau(wahl.slice(2));
  if (wahl?.startsWith?.('a:')) return kFrageForm();
  return seitenHilfe();
}
const KDAUERN = [[0, 'Gesperrt'], ...[...Array(24)].map((_, i) => [i * 15 + 15, kDauer(i * 15 + 15)]), [-1, 'Ohne Grenze']];
const KFMAX = 6, KMAX = { woche: 168, monat: 744 }, KMITN = [15, 30, 45, 60, 90, 120, 180, 240, 360].map(m => [m, kDauer(m)]);
const kTagFeld = (i, name) => {
  const t = entw.tage[i];
  return `<div class="ktag"><div class="ktz"><b>${name}</b><select class="feld" data-kt="${i}" aria-label="${name}, erlaubte Zeit">${optl(mitListe(KDAUERN, t.minuten, kDauer), t.minuten)}</select></div>${t.minuten ? `<div class="ktz m s"><span>Feste Uhrzeiten</span>${sw(t.um, 'k_um', i, name + ', feste Uhrzeiten')}</div>${t.um ? `<div class="ch" role="group" aria-label="${name}, Uhrzeiten" style="margin:9px 0">${[['1', 'Gesperrt von, bis'], ['', 'Offen von, bis']].map(x => `<button data-m="k_usp" data-w="${i}|${x[0]}" aria-pressed="${t.sperr == !!x[0]}">${x[1]}</button>`).join('')}</div>` + t.fe.map((f, k) => `<div class="zt"><input class="feld" type="time" data-kvon="${i}" data-nr="${k}" value="${esc(f.von)}" aria-label="${name}, Zeitfenster ${k + 1}, von"><span>bis</span><input class="feld" type="time" data-kbis="${i}" data-nr="${k}" value="${esc(f.bis)}" aria-label="${name}, Zeitfenster ${k + 1}, bis">${t.fe.length > 1 ? `<button class="ib" data-m="k_fweg" data-w="${i}|${k}" aria-label="${name}, Zeitfenster ${k + 1} entfernen">${I('x')}</button>` : ''}</div>`).join('') + (t.fe.length < KFMAX - t.sperr ? `<button class="lk" data-m="k_fplus" data-w="${i}">Weiteres Zeitfenster</button>` : `<p class="m s" style="margin-top:9px">Mehr als ${KFMAX - t.sperr} Zeitfenster am Tag gehen nicht.</p>`) : ''}` : ''}</div>`;
};
// Aus dem Entwurf wird, was der Server erwartet.
const kAusEntw = e => ({ id: e.id, name: e.name.trim(), fuer: e.wer, kategorien: e.ganz ? [] : e.kat, dienste: e.ganz ? [] : e.dienst, ausnahmen: e.ganz ? e.kat : [], ausnahme_dienste: e.ganz ? e.dienst : [], gemeinsam: e.gem, zeitraum: e.kont ? e.zr : '', gesamt: e.kont ? e.gesamt : 0, mitnehmen: e.mit ? e.mitn : 0, seit: e.seit, an: e.an, tage: e.tage.map(t => { const l = t.um && t.minuten ? t.fe.filter(f => f.von || f.bis) : []; return kTag(t.minuten, t.sperr && l.length ? kUmkehr(l) : l, t.sperr); }) });
const kSatz = () => { const z = kAusEntw(entw); return !entw.wer.length || !entw.ganz && !wasL(entw).length ? 'Wähle aus, was das Zeitkonto betrifft und für wen es gilt.' : esc(`${kWas(z)} für ${kFuer(z)}. ${kRegelText(z)} ${entw.gem ? 'Alle Geräte teilen sich diese Zeit.' : 'Jedes Gerät hat seine eigene Zeit.'}${z.zeitraum == 'woche' && z.tage.every(t => t.minuten >= 0) && z.tage.reduce((n, t) => n + t.minuten, 0) <= z.gesamt ? ' Das Kontingent begrenzt nichts, weil alle Tage zusammen nicht mehr ergeben.' : ''}`); };
const kFehler = z => {
  if (!z.name) return 'Gib dem Zeitkonto einen Namen, zum Beispiel Videos.';
  if (!entw.ganz && !z.kategorien.length && !z.dienste.length) return 'Wähle mindestens einen Dienst oder eine Kategorie.';
  if (!z.fuer.length) return 'Wähle, für wen das Zeitkonto gilt.';
  if (z.zeitraum && !(z.gesamt > 0)) return 'Gib an, wie viele Stunden das Kontingent hat.';
  if (z.zeitraum && z.gesamt > KMAX[z.zeitraum] * 60) return `${z.zeitraum == 'monat' ? 'Ein Monat' : 'Eine Woche'} hat höchstens ${KMAX[z.zeitraum]} Stunden.`;
  for (const [i, t] of entw.tage.entries()) {
    if (!t.um || !t.minuten) continue;
    const l = kFenster({ weitere: t.fe }), wo = (entw.einzeln ? KTAGE[i] : i < 5 ? 'Schultage' : 'Wochenende') + ': ';
    if (l.some(f => !f.von && !f.bis)) return wo + 'In einem Zeitfenster fehlt die Uhrzeit.';
    if (t.sperr) {
      if (l.some(f => f.von == f.bis)) return wo + 'Anfang und Ende müssen verschieden sein.';
      if (!kUmkehr(l).length) return wo + 'Damit wäre der ganze Tag gesperrt. Stell die erlaubte Zeit stattdessen auf „Gesperrt“.';
      continue;
    }
    if (l.some(f => f.bis && f.von >= f.bis)) return wo + 'Der Anfang muss vor dem Ende liegen. Für Zeiten über Mitternacht nimm zwei Zeitfenster.';
    if (l.some((f, k) => k && (!l[k - 1].bis || f.von < l[k - 1].bis))) return wo + 'Zwei Zeitfenster überschneiden sich.';
  }
  return '';
};
const kForm = () => {
  const e = entw, seg = (m, zwei, a, b) => `<div class="ch"><button data-m="${m}" data-w="" aria-pressed="${!zwei}">${a}</button><button data-m="${m}" data-w="1" aria-pressed="${zwei}">${b}</button></div>`;
  const kat = [...new Set([...(S0.kategorien || []), ...e.kat, ...(e.ganz ? ['Lernen'] : [])])], chips = (a, l) => kat.map(k => `<button ${a}="${esc(k)}" aria-pressed="${l.includes(k)}">${FI(KATS[k] || 'globe', kf(k))}${esc(k)}</button>`).join('');
  return `<div class="kd" data-form><div><h2>${e.id ? 'Zeitkonto ändern' : 'Neues Zeitkonto'}</h2></div>${zu}</div>
<label class="lab">Name<input class="feld" id="kname" value="${esc(e.name)}" maxlength="60" placeholder="Zum Beispiel Videos" autocomplete="off"></label>
<div class="ab"><h3>Was wird begrenzt?</h3>${seg('k_ganz', e.ganz, 'Nur Ausgewähltes', 'Alles außer Ausgewähltem')}<p class="m s" style="margin-top:8px">${e.ganz ? 'Was du hier auswählst, bleibt immer offen und zählt nicht mit.' : 'Was du hier auswählst, zählt mit und ist danach gesperrt. Alles andere bleibt offen.'}</p><h4>Ganze Kategorien</h4><div class="ch">${chips('data-ek', e.kat) || '<span class="m">Die Kategorien werden gerade geladen.</span>'}</div>${dienstWahl(e)}</div>
<div class="ab"><h3>Für wen</h3>${werWahl(e.wer, 'ew')}<p class="m s" style="margin-top:8px">Ein Zeitkonto für ein einzelnes Gerät geht vor dem seiner Gruppe.</p></div>
<div class="ab"><h3>Wie die Zeit zählt</h3>${seg('k_gem', e.gem, 'Jedes Gerät für sich', 'Alle zusammen')}</div>
<div class="ab"><h3>Erlaubte Zeit am Tag</h3>${seg('k_einz', e.einzeln, 'Schultage und Wochenende', 'Jeden Tag einzeln')}${e.einzeln ? KTAGE.map((t, i) => kTagFeld(i, t)).join('') : kTagFeld(0, 'Schultage') + kTagFeld(5, 'Wochenende')}${e.tage.some(t => t.um && t.minuten) ? `${e.tage.some(t => t.um && t.minuten && t.sperr) ? '<p class="m s" style="margin-bottom:6px">Gesperrt von 20:00 bis 07:00 heißt: am selben Tag morgens bis 7 Uhr und abends ab 20 Uhr.</p>' : ''}<p class="m s">Lässt du eine Uhrzeit leer, gilt das Zeitfenster ab oder bis Mitternacht.</p>` : ''}</div>
<div class="ab"><h3>Kontingent und Ansparen</h3>
<div class="ktag"><div class="ktz"><div><b>Kontingent</b><p class="m s">Eine Summe für die Woche oder den Monat. Uhrzeiten und die Grenze am Tag gelten weiter.</p></div>${sw(e.kont, 'k_kont', '', 'Kontingent')}</div>${e.kont ? `<div class="kmehr">${seg('k_zr', e.zr == 'monat', 'Pro Woche', 'Pro Monat')}<label class="ktz"><span>Stunden</span><input class="feld" id="kstd" type="number" inputmode="decimal" min="0" max="${KMAX[e.zr]}" step="any" value="${e.gesamt ? +(e.gesamt / 60).toFixed(2) : ''}"></label><p class="m s">Soll nur das Kontingent zählen, stell die Tage auf „Ohne Grenze“. Geschenkte Zeit zählt nicht mit.</p></div>` : ''}</div>
<div class="ktag"><div class="ktz"><div><b>Übrige Zeit mitnehmen</b><p class="m s">Was am Tag übrig bleibt, kommt am nächsten dazu. Montags beginnt es neu.</p></div>${sw(e.mit, 'k_mit', '', 'Übrige Zeit mitnehmen')}</div>${e.mit ? `<div class="kmehr"><label class="ktz"><span>Höchstens</span><select class="feld" id="kmitn">${optl(mitListe(KMITN, e.mitn, kDauer), e.mitn)}</select></label></div>` : ''}</div></div>
<div class="ab ktz"><b>Eingeschaltet</b>${sw(e.an, 'k_ein', '', 'Zeitkonto eingeschaltet')}</div>
<div class="satz2" id="ksatz">${kSatz()}</div>${fehlz()}
<div class="zeile"><button class="btn h" data-m="k_sp">Speichern</button>${e.id ? `<button class="btn rot" style="flex:none" data-m="k_weg" data-w="${esc(e.id)}" data-sicher="Wirklich löschen?">Löschen</button>` : ''}</div>`;
};
// Was in der Hausaufgabenzeit gesperrt oder offen ist
const kLernForm = () => {
  const e = entw, l = kFilterKat(false).filter(k => k != 'Lernen');
  return `<div class="kd" data-form>${FT('schule', kf('Lernen'))}<div><h2>Hausaufgabenzeit</h2><span class="m">für ${esc(wname(e.lern))}</span></div>${zu}</div>
<div class="ab"><div class="ch">${[['1', 'Ausgewähltes sperren'], ['', 'Ausgewähltes erlauben']].map(x => `<button data-m="k_lart" data-w="${x[0]}" aria-pressed="${e.sperren == !!x[0]}">${x[1]}</button>`).join('')}</div><p class="m s" style="margin-top:8px">${e.sperren ? 'Nur was du hier auswählst, ist in der Zeit gesperrt. Alles andere bleibt offen.' : 'In der Zeit ist alles zu. Offen sind Lernseiten, erlaubte Seiten und was du hier auswählst.'}</p></div>
<div class="ab"><h3>Ganze Kategorien</h3><div class="ch">${[...new Set([...l, ...e.kat])].map(k => `<button data-ek="${esc(k)}" aria-pressed="${e.kat.includes(k)}">${FI(KATS[k] || 'globe', kf(k))}${esc(k)}</button>`).join('') || '<span class="m">Die Kategorien werden gerade geladen.</span>'}</div>${dienstWahl(e)}</div>
<p class="m s" style="margin-bottom:14px">Die Zeit startest du links, die Auswahl bleibt gespeichert.</p>${fehlz()}
<div class="zeile"><button class="btn h" data-m="k_lsp">Speichern</button>${kInfo('lern_wahl').some(x => x.ziel == e.lern) ? '<button class="btn" style="flex:none" data-m="k_lweg">Zurücksetzen</button>' : ''}</div>`;
};
const kFrageForm = () => {
  const [k, g] = wahl.slice(2).split('|'), z = kInfo('zeiten').find(x => x.id == k), s = z?.stand?.find(x => x.geraet == g); if (!s) return steht();
  return `<div class="kd" data-form>${FT(...kBild(z))}<div><h2>Mehr Zeit anfragen</h2><span class="m">${esc(z.name)}${g == '*' ? '' : ', ' + esc(s.name || gname(g))}</span></div>${zu}</div>
<div class="ab"><h3>Wie viel mehr</h3><div class="ch">${[15, 30, 60].map(m => `<button data-eins="kmin" data-wert="${m}" aria-pressed="${m == 30}">${kDauer(m)}</button>`).join('')}</div></div>
<label class="lab">Wofür, freiwillig<textarea class="feld" id="kwofuer" rows="3" maxlength="200" placeholder="Der Film ist gleich zu Ende"></textarea></label>${fehlz()}
<div class="zeile"><button class="btn h" data-m="k_senden">Anfragen</button></div>`;
};

// Vorlagen. Der Plan entsteht bei jedem Aufruf neu aus dem geltenden Stand. Was
// schon passt, wird nicht noch einmal angelegt, auch nicht nach einem Abbruch.
function kPlan(alter, ziel) {
  const v = KALTER[alter], l = structuredClone(regeln), da = kInfo('zeiten').filter(z => z.aenderbar && !z.andere && z.fuer.length == 1 && z.fuer[0] == ziel);
  const mein = t => l.filter(r => r.an && r.aend && !r.andere && r.tat == t && r.art == 'kat' && !r.von && !r.tage?.length && r.wer.length == 1 && r.wer[0] == ziel);
  const dazu = (t, k) => { let r = mein(t)[0]; if (!r) l.push(r = { id: '', tat: t, art: 'kat', kat: [], dienst: [], dom: '', wer: [ziel], von: '', bis: '', an: true }); r.kat.push(...k); };
  const auf = KALLE.filter(k => !v.block.includes(k) && mein('b').some(r => r.kat.includes(k)));
  mein('b').forEach(r => r.kat = r.kat.filter(k => !auf.includes(k)));
  mein('e').forEach(r => r.kat = r.kat.filter(k => !v.block.includes(k)));
  const zu1 = v.block.filter(k => !regelWirkt(ziel, k, '', l).b); if (zu1.length) dazu('b', zu1);
  if (v.lernen && !l.some(r => r.an && r.tat == 'e' && !r.von && !r.tage?.length && r.kat.includes('Lernen') && r.wer.some(w => kette(ziel).includes(w)))) dazu('e', ['Lernen']);
  const kinder = {};
  if (!kGilt(kInfo('safesearch'), ziel)) kinder.safesearch = true;
  if (!!v.nur != kInfo('nur_erlaubt').includes(ziel) && !(v.nur && kGilt(kInfo('nur_erlaubt'), ziel))) kinder.nur_erlaubt = !!v.nur;
  const passt = kat => da.find(z => !z.dienste.length && kGleich(z.kategorien, kat));
  const zeiten = v.zeiten.map(([name, kat, s, w]) => {
    const alt = passt(kat), tag = t => ({ minuten: t[0], von: t[1], bis: t[2] });
    return { alt, neu: { ...(alt ? kRoh(alt) : { id: '', name, fuer: [ziel], kategorien: kat, dienste: [], ausnahmen: kat.length ? [] : ['Lernen'], gemeinsam: false, zeitraum: '', gesamt: 0, mitnehmen: 0, seit: '' }), an: true, tage: KTAGE.map((_, i) => tag(i < 5 ? s : w)) } };
  });
  const aus = [[], KVS].filter(k => !v.zeiten.some(z => kGleich(z[1], k))).map(passt).filter(z => z?.an);
  return {
    v, auf, zu1, kinder, zeiten, aus,
    regeln: l.filter(r => !r.id || JSON.stringify(r) != JSON.stringify(regeln.find(x => x.id == r.id))),
    konten: [...zeiten.filter(x => !x.alt || JSON.stringify(x.neu) != JSON.stringify(kRoh(x.alt))).map(x => x.neu), ...aus.map(z => ({ ...kRoh(z), an: false }))]
  };
}
const kVorschau = k => {
  const p = kPlan(k, kZiel), v = p.v, punkt = (sy, c, t, x) => `<div class="pkt">${FT(sy, c)}<div><b>${t}</b><p>${x}</p></div></div>`, leer = !p.regeln.length && !p.konten.length && !Object.keys(p.kinder).length;
  return `<div class="kd">${FT('schule', kf('Lernen'))}<div><h2>${v.name}</h2><span class="m">für ${esc(wname(kZiel))}</span></div>${zu}</div><p class="m" style="margin-bottom:6px">Das stellt die Vorlage ein:</p>
<div class="ab">${p.zeiten.map(x => punkt(...kBild(x.neu), esc(x.neu.name), esc(`${kWas(x.neu)}. ${kRegelText(x.neu)} ${x.neu.gemeinsam ? 'Alle Geräte teilen sich die Zeit.' : 'Jedes Gerät hat seine eigene Zeit.'}`) + (x.alt ? ' Dein vorhandenes Zeitkonto wird angepasst.' : ''))).join('') || punkt('clock', 'var(--c1)', 'Keine Zeitgrenze', p.aus.length ? 'Ausgeschaltet ' + (p.aus.length == 1 ? 'wird' : 'werden') + ': ' + esc(und(p.aus.map(z => z.name))) + '.' : 'Die Vorlage legt kein Zeitkonto an.')}
${v.nur ? punkt('ok', 'var(--ok)', 'Alles zu, Ausgewähltes erlaubt', 'Offen sind Lernseiten und was du selbst erlaubst. Alles andere ist zu.') : ''}
${punkt('stop', 'var(--bad)', 'Gesperrt', esc(und(v.block)) + '.')}
${p.auf.length ? punkt('ok', 'var(--ok)', 'Nicht mehr gesperrt', esc(und(p.auf)) + '.') : ''}${p.kinder.nur_erlaubt === false ? punkt('ok', 'var(--ok)', 'Alles offen, Ausgewähltes gesperrt', 'Bisher war alles zu, was du nicht erlaubt hast.') : ''}
${punkt('shield', 'var(--c1)', 'Jugendfreie Suche', 'Suchmaschinen zeigen nur jugendfreie Treffer.')}</div>
<p class="m s" style="margin-bottom:14px">Deine anderen Regeln und Zeitkonten bleiben. Danach kannst du alles einzeln ändern.</p>${fehlz()}<div class="zeile"><button class="btn h" data-m="k_nimm" data-w="${k}" ${leer ? 'disabled' : ''}>${leer ? 'Ist schon so eingestellt' : 'Vorlage übernehmen'}</button></div>`;
};
async function kUebernimm(alter, ziel) {
  try {
    const p = kPlan(alter, ziel);
    for (const r of p.regeln) await (wasL(r).length ? api('PUT', 'regeln', roh(r)) : api('DELETE', 'regeln/' + r.id));
    if (Object.keys(p.kinder).length) await api('PUT', 'kinder', { ziel, ...p.kinder });
    for (const z of p.konten) await api('PUT', 'zeiten', z);
  } catch (e) { await lade().catch(() => { }); throw e; } // der nächste Versuch macht dort weiter
}

// Für die Gerätespalte und für „Steht an“
function kinderZeit(d) {
  const l = kStand(d), r = kFrist('ruhe', 'd:' + d.id), h = kFrist('lernen', 'd:' + d.id); if (!l.length && !h && !r) return '';
  return `<div class="ab"><h3>Zeit heute</h3>${r ? `<p class="m" style="margin-bottom:4px">Internet-Pause bis ${uhr(laeuft(r.bis))} Uhr</p>` : ''}${h ? `<p class="m" style="margin-bottom:4px">Hausaufgabenzeit bis ${uhr(laeuft(h.bis))} Uhr</p>` : ''}${l.map(([z, s]) => `<div class="top"><span class="cut">${esc(z.name)}</span><span class="m num s">${s.code == 'Z2' ? 'Gerade nicht erlaubt' : kRest(s)}</span>${kBalken(z, s)}</div>${kZusatz(z, s) ? `<p class="m s num kzus">${kZusatz(z, s)}</p>` : ''}`).join('')}<button class="lk" data-m="k_ziel" data-w="d:${esc(d.id)}">${darfRegeln() ? 'Zeiten ändern' : 'Meine Zeit ansehen'}</button></div>`;
}
function wunschText(a) {
  const z = kInfo('zeiten').find(x => x.id == a.konto);
  return `<b>${kDauer(a.minuten)} mehr</b> bei ${z ? '„' + esc(z.name) + '“' : 'einem Zeitkonto'}${a.name == gname(a.geraet) ? '' : ' für ' + esc(gname(a.geraet))}, gefragt ${wann1(new Date(a.zeit))}.${a.text ? `<br>„${esc(a.text)}“` : ''}`;
}

const kEntw = z => {
  const l = z.tage.map(t => { const f = kFenster(t), sperr = !f.length || !!t.sperrzeit; return { minuten: t.minuten, um: !!f.length, sperr, fe: !f.length ? [{ von: '20:00', bis: '07:00' }] : sperr ? kUmkehr(f, true) : f }; }), ganz = !z.kategorien.length && !z.dienste.length;
  return { id: z.id, name: z.name, wer: z.fuer, kat: ganz ? z.ausnahmen || [] : z.kategorien, dienst: ganz ? z.ausnahme_dienste || [] : z.dienste, ander: ganz ? [[], []] : [['Lernen'], []], ganz, gem: z.gemeinsam, kont: !!z.zeitraum, zr: z.zeitraum || 'woche', gesamt: z.gesamt || 600, mit: !!z.mitnehmen, mitn: z.mitnehmen || 60, seit: z.seit || '', an: z.an, tage: l, einzeln: !kZweiteilig(z.tage), aend: z.aenderbar };
};
const kTausch = e => { e.ganz = !e.ganz;[[e.kat, e.dienst], e.ander] = [e.ander, [e.kat, e.dienst]]; }; // jede Art behält ihre Auswahl
const kTagSetz = (i, f) => (entw.einzeln ? [i] : i < 5 ? [0, 1, 2, 3, 4] : [5, 6]).forEach(j => f(entw.tage[j]));
const KM = {
  k_ziel: w => { kZiel = w; geh('kinder'); if (darfRegeln()) $('#kziel')?.scrollIntoView({ block: 'center' }); },
  k_neu: () => { entw = kEntw({ id: '', name: '', fuer: kZiel ? [kZiel] : [], kategorien: [], dienste: [], gemeinsam: false, an: true, aenderbar: true, tage: KTAGE.map((_, i) => ({ minuten: i < 5 ? 120 : 180, von: '', bis: '' })) }); entw.kat = ['Lernen']; kTausch(entw); edS = ''; waehle('z:'); $('#kname').focus(); },
  k_auf: w => { entw = structuredClone(kEntw(kInfo('zeiten').find(z => z.id == w))); edS = ''; waehle('z:' + w); },
  k_ganz: w => { if (entw.ganz != !!w) kTausch(entw); fehler = ''; kNeuZeichnen(); },
  k_gem: w => { entw.gem = !!w; kNeuZeichnen(); },
  k_einz: w => { entw.einzeln = !!w; if (!w) entw.tage = KTAGE.map((_, i) => structuredClone(entw.tage[i < 5 ? 0 : 5])); kNeuZeichnen(); },
  k_usp: w => { const [i, s] = w.split('|'); kTagSetz(+i, t => { if (t.sperr == !!s) return; const l = t.fe.filter(f => f.von || f.bis); t.sperr = !!s; if (l.length) t.fe = kUmkehr(l, t.sperr); if (!t.fe.length) t.fe = [{ von: '', bis: '' }]; }); fehler = ''; kNeuZeichnen(); },
  k_um: w => { const an = !entw.tage[+w].um; kTagSetz(+w, t => t.um = an); kNeuZeichnen(); },
  k_fplus: w => { kTagSetz(+w, t => t.fe.push({ von: '', bis: '' })); kNeuZeichnen(); [...document.querySelectorAll(`[data-kvon="${w}"]`)].at(-1)?.focus(); },
  k_fweg: w => { const [i, k] = w.split('|'); kTagSetz(+i, t => t.fe.splice(+k, 1)); fehler = ''; kNeuZeichnen(); $(`#seite [data-m=k_fplus][data-w="${i}"]`)?.focus({ preventScroll: true }); },
  k_kont: () => { entw.kont = !entw.kont; fehler = ''; kNeuZeichnen(); },
  k_zr: w => { entw.zr = w ? 'monat' : 'woche'; kNeuZeichnen(); },
  k_mit: () => { entw.mit = !entw.mit; kNeuZeichnen(); },
  k_ein: () => { entw.an = !entw.an; kNeuZeichnen(); },
  k_sp: () => inForm(async () => { const z = kAusEntw(entw), f = kFehler(z); if (f) throw new Error(f); await api('PUT', 'zeiten', z); }, 'Zeitkonto gespeichert, gilt ab sofort'),
  k_weg: w => inForm(() => api('DELETE', 'zeiten/' + w), 'Zeitkonto gelöscht'),
  k_an: w => { const z = kRoh(kInfo('zeiten').find(x => x.id == w)); if (entw?.id == w) entw.an = !z.an; tu(() => api('PUT', 'zeiten', { ...z, an: !z.an }), `${z.name} ist ${z.an ? 'ausgeschaltet' : 'eingeschaltet'}`, () => api('PUT', 'zeiten', z)); },
  k_plus: w => { const [k, geraet, m] = w.split('|'), z = kInfo('zeiten').find(x => x.id == k), n = geraet == '*' ? 'alle zusammen' : gname(geraet); tu(() => api('POST', `zeiten/${k}/bonus`, { geraet, minuten: +m }), `${z.name}, ${n}: ${m == '1440' ? 'heute ohne Grenze' : kDauer(+m) + ' mehr'}`, () => api('POST', `zeiten/${k}/bonus`, { geraet, minuten: -m })); },
  k_zurueck: w => { const [k, geraet] = w.split('|'), s = kInfo('zeiten').find(x => x.id == k).stand.find(x => x.geraet == geraet); tu(async () => { for (let b = s.bonus; b;) { const n = Math.max(-1440, Math.min(1440, b)); await api('POST', `zeiten/${k}/bonus`, { geraet, minuten: -n }); b -= n; } }, 'Bonus zurückgenommen'); },
  k_frag: w => { waehle('a:' + w); $('#kwofuer').focus(); },
  k_senden: () => { // Bei gemeinsamer Zeit steht das erste eigene Gerät für alle
    const [konto, g] = wahl.slice(2).split('|'), z = kInfo('zeiten').find(x => x.id == konto), geraet = g == '*' ? D.find(d => stufe(z.fuer, d) >= 0)?.id || g : g;
    inForm(() => api('POST', 'anfragen', { geraet, konto, minuten: +eins('kmin'), text: $('#kwofuer').value.trim() }), 'Mehr Zeit angefragt');
  },
  k_schalt: w => { const ziel = kZiel, an = !kInfo(w).includes(ziel), t = 'Jugendfreie Suche', f = b => () => api('PUT', 'kinder', { ziel, [w]: b }); tu(f(an), `${t}: für ${wname(ziel)} ${an ? 'eingeschaltet' : 'ausgeschaltet'}`, f(!an)); },
  k_filt: w => { const ziel = kZiel, an = !!w; if (kInfo('nur_erlaubt').includes(ziel) == an) return; const f = b => () => api('PUT', 'kinder', { ziel, nur_erlaubt: b }); tu(f(an), an ? `Für ${wname(ziel)} ist jetzt alles zu, außer dem Erlaubten` : `Für ${wname(ziel)} ist jetzt alles offen, außer dem Gesperrten`, f(!an)); },
  // Schnell hintereinander Angetipptes nacheinander speichern, jede Änderung baut auf der vorigen auf.
  k_fchip: (k, knopf) => {
    const ziel = kZiel, b = !wirkt(ziel, k).b; knopf.setAttribute('aria-pressed', knopf.getAttribute('aria-pressed') != 'true');
    kReihe = kReihe.then(() => tu(() => schalteDienst(ziel, k, '', b), `${k} ist für ${wname(ziel)} ${b ? 'gesperrt' : 'erlaubt'}`, () => schalteDienst(ziel, k, '', !b)));
  },
  k_lern: w => { const l = kLern(w), a = x => [x?.kategorien || [], x?.dienste || []], [an, ander] = l.sperren ? [a(l.zu), a(l.offen)] : [a(l.offen), l.ziel ? a(l.zu) : [['Streaming', 'Spiele', 'Social Media'].filter(k => S0.kategorien?.includes(k)), []]]; entw = structuredClone({ lern: w, sperren: l.sperren, kat: an[0], dienst: an[1], ander }); edS = ''; waehle('l:' + w); },
  k_lart: w => { const e = entw; if (e.sperren == !!w) return; e.sperren = !e.sperren;[[e.kat, e.dienst], e.ander] = [e.ander, [e.kat, e.dienst]]; fehler = ''; kNeuZeichnen(); },
  k_lsp: () => inForm(() => { const e = entw, a = ([kategorien, dienste]) => ({ kategorien, dienste }), hier = a([e.kat, e.dienst]), dort = a(e.ander); if (e.sperren && !wasL(e).length) throw new Error('Wähle mindestens einen Dienst oder eine Kategorie.'); return api('PUT', 'kinder', { ziel: e.lern, lern_wahl: { sperren: e.sperren, zu: e.sperren ? hier : dort, offen: e.sperren ? dort : hier } }); }, 'Auswahl für die Hausaufgabenzeit gespeichert'),
  k_lweg: () => { const ziel = entw.lern; inForm(() => api('PUT', 'kinder', { ziel, lern_wahl: { weg: true } }), 'Auswahl zurückgesetzt'); },
  k_umg: () => {
    const ziel = kZiel, b = KUMG.some(k => !wirkt(ziel, k).b), ks = KUMG.filter(k => wirkt(ziel, k).b != b);
    const f = an => async () => { for (const k of ks) { await schalteDienst(ziel, k, '', an); await lade(); } }; // jede Änderung baut auf der vorigen auf
    tu(f(b), `VPN, Proxys und fremdes DNS sind für ${wname(ziel)} ${b ? 'gesperrt' : 'erlaubt'}`, f(!b));
  },
  k_frist: w => { const [art, m, ziel] = w.split('|'), t = art == 'ruhe' ? 'Internet-Pause' : 'Hausaufgabenzeit', f = minuten => () => api('POST', art, { ziel, minuten }); tu(f(+m), +m ? `${t} für ${wname(ziel)}: ${kDauer(+m)}` : t + ' beendet', +m ? f(0) : null); },
  k_seite: w => neueRegel({ tat: w, art: 'dom', wer: [kZiel] }),
  k_vorl: w => waehle('v:' + w),
  k_nimm: w => { const ziel = kZiel; inForm(() => kUebernimm(w, ziel), `Vorlage „${KALTER[w].name}“ gilt jetzt für ${wname(ziel)}`); }
};

document.addEventListener('input', e => {
  const t = e.target, d = t.dataset; if (!S0 || !entw?.tage) return;
  if (t.id == 'kname') entw.name = t.value;
  else if (t.id == 'kstd') entw.gesamt = Math.round(t.value * 60);
  else if (d.kvon) kTagSetz(+d.kvon, x => x.fe[+d.nr].von = t.value);
  else if (d.kbis) kTagSetz(+d.kbis, x => x.fe[+d.nr].bis = t.value);
  else return;
  $('#ksatz').innerHTML = kSatz();
});
document.addEventListener('change', e => {
  const t = e.target; if (!S0) return;
  if (t.id == 'kziel') { kZiel = t.value; alles(); }
  else if (t.id == 'kmitn' && entw?.tage) { entw.mitn = +t.value; kNeuZeichnen(); }
  else if (t.dataset.kt && entw?.tage) { kTagSetz(+t.dataset.kt, x => x.minuten = +t.value); kNeuZeichnen(); }
});
document.addEventListener('toggle', e => { const k = e.target.dataset?.kauf; if (k) e.target.open ? kOffen.add(k) : kOffen.delete(k); }, true);
