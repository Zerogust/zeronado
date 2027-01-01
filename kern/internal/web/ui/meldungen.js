'use strict';
// Meldungen: was der Server bemerkt hat, wohin er es schickt und welche Geräte
// der Wächter beobachtet. Dazu der Betrugsschutz in den Einstellungen. Bausteine
// aus mehr.js stehen nur innerhalb von Funktionen, die Datei kommt später.

// Einstellungen mit eigenem Weg zum Server: XQ holt den letzten Stand, XL lädt neu.
let MD = null, WA = null, WG = null, BT = null, mT = 'neu', mNeu = new Set(), mKi = {};
const XP = { webfilter: x => ({ einstellungen: x }) }; // braucht eine Hülle
const XQ = { meldungen: () => MD, waechter: () => WA, betrug: () => BT };
const xholt = async (q, f) => { try { f(await api('GET', q)); return true; } catch { return false; } };
const XL = {
  meldungen: () => xholt('meldungen', x => MD = x),
  waechter: () => xholt('waechter', x => WA = x),
  betrug: () => xholt('betrug', x => BT = x)
};
const xhol = (q, p) => p.split('.').reduce((o, k) => o?.[k], XQ[q]()?.einstellungen);
const xteil = (p, w) => p.split('.').reduceRight((o, k) => ({ [k]: o }), w);
async function xsetze(q, p, w, text = 'Gespeichert', feld) {
  const alt = xhol(q, p), setz = async x => { await api('PUT', q, (XP[q] || (y => y))(xteil(p, x))); await XL[q](); };
  if (!await tu(() => setz(w), text, () => setz(alt)) && feld?.tagName != 'INPUT') alles();
}
const xsch = (q, p, t, x) => ez(t, x, sw(xhol(q, p), 'xan', q + '|' + p, t));
const xwahl = (q, p, t, x, l) => ez(t, x, `<select class="feld kurz" data-x="${q}|${p}" aria-label="${esc(t)}">${optl(l, xhol(q, p))}</select>`);
const xfeld = (q, p, t, a = '') => `<input class="feld" data-x="${q}|${p}" value="${esc(xhol(q, p))}" aria-label="${esc(t)}" autocomplete="off" spellcheck="false" ${a}>`;
const xein = (q, p, t, x, ph) => ez(t, x, xfeld(q, p, t, `placeholder="${esc(ph)}"`).replace('class="feld"', 'class="feld kurz"'));
const auf = (k, t, h) => `<details data-kauf="${k}" ${kOffen.has(k) ? 'open' : ''}><summary>${t}</summary>${h}</details>`;
const xsend = t => { const [q, p] = t.dataset.x.split('|'), alt = xhol(q, p), w = t.value.trim(); if (String(alt ?? '') != w) xsetze(q, p, typeof alt == 'number' ? +w : w, undefined, t); };
// Uhrzeiten entstehen Ziffer für Ziffer, gespeichert wird erst beim Verlassen des Feldes.
document.addEventListener('change', e => { if (S0 && e.target.dataset?.x && e.target.type != 'time') xsend(e.target); });
document.addEventListener('keydown', e => { if (e.key == 'Enter' && e.target.dataset?.x && e.target.type == 'time') e.target.blur(); });
document.addEventListener('focusout', e => { if (S0 && e.target.dataset?.x && e.target.type == 'time' && e.target.value && e.target.isConnected) xsend(e.target); });

// Laden und zählen
const meldZahl = () => !MD || !WA ? 0 : WA.offen.length + MD.ereignisse.filter(e => !e.gelesen && !(e.art == 'auffaellig' && WA.offen.some(f => f.geraet == e.geraet))).length;
async function ladeMeld() {
  if (!S0 || !admin()) return;
  const alt = JSON.stringify([MD, WA]);
  await Promise.all([XL.meldungen(), XL.waechter()]);
  if (!S0 || JSON.stringify([MD, WA]) == alt) return;
  gelesen(); if (seite == 'meld' && !beschaeftigt()) alles(); else nav();
}
// Was auf dem Bildschirm steht, gilt als gelesen. Bis man die Seite verlässt, bleibt es als neu erkennbar.
function gelesen() {
  if (seite != 'meld' || mT != 'neu' || document.hidden || !MD) return;
  const l = MD.ereignisse.filter(e => !e.gelesen); if (!l.length) return;
  l.forEach(e => { mNeu.add(e.id); e.gelesen = true; });
  api('POST', 'meldungen/gelesen', { ids: l.map(e => e.id) }).catch(() => { });
}
function meldOeffne() { mNeu = new Set(); gelesen(); if (mNeu.size) alles(); ladeMeld(); }
setInterval(() => { if (S0 && !document.hidden && !$('#app').hidden) ladeMeld(); }, 20000);

// Eingang
const STUFE = { niedrig: 'Etwas ungewöhnlich', mittel: 'Ungewöhnlich', hoch: 'Sehr ungewöhnlich' };
const MART = { neues_geraet: ['phone', 'var(--c1)'], umgehung: ['shield', 'var(--warnp)'], wunsch: ['leute', 'var(--g1)'], zeit: ['clock', 'var(--g1)'], aufloesung: ['globe', 'var(--c1)'], server: ['server', 'var(--c1)'], liste: ['list', 'var(--c1)'], auffaellig: ['bell', 'var(--warnp)'], sicherung: ['disk', 'var(--c1)'], fassung: ['pfeil', 'var(--c1)'] };
const mZiel = e => {
  const d = ger(e.geraet), lk = (t, a) => `<button class="lk" ${a}>${t}</button>`;
  return { neues_geraet: d && lk(d.neu ? 'Benennen' : 'Gerät ansehen', `data-d="${esc(d.id)}"`), umgehung: d && lk('Gerät ansehen', `data-d="${esc(d.id)}"`), wunsch: (S0.anfragen || []).some(a => a.geraet == e.geraet) && lk('Beantworten', 'data-s="start"'), zeit: lk('Kinderschutz öffnen', 'data-s="kinder"'), aufloesung: lk('Auflösung öffnen', 'data-s="aufl"'), server: lk('Server öffnen', 'data-s="server"'), liste: lk('Listen öffnen', 'data-s="listen"'), auffaellig: d && lk('Ansehen', `data-m="wg" data-w="${esc(d.id)}"`), sicherung: lk('Sicherung öffnen', 'data-m="etab" data-w="sich"') }[e.art] || '';
};
const mZeile = e => { const [sy, f] = MART[e.art] || ['bell', 'var(--c1)'], d = ger(e.geraet), n = d?.name || e.name; return `<li class="me">${FT(sy, f)}<div><b>${esc(e.titel || MD.arten.find(a => a.id == e.art)?.name)}</b>${mNeu.has(e.id) ? '<span class="marke1">Neu</span>' : ''}<p class="m s">${n && !(e.text || '').includes(n) ? esc(n) + ': ' : ''}${esc(e.text)}${e.domain ? ` <span class="num">${esc(e.domain)}</span>` : ''}</p>${mZiel(e)}</div><span class="m s num">${uhr(new Date(e.zeit))} Uhr${e.anzahl > 1 ? `<i>, </i><br>${z(e.anzahl)}-mal` : ''}</span></li>`; };
const mFund = f => { const d = ger(f.geraet); return `<section class="fund ${wahl == 'w:' + f.geraet ? 'on' : ''}">${FT(d?.sy || 'bell', 'var(--warnp)')}<div><b>${esc(d?.name || 'Entferntes Gerät')}: ${esc(f.titel)}</b><span class="m s">${STUFE[f.stufe]}${f.blockiert ? ', wurde blockiert' : ''}, ${wann1(new Date(f.zuletzt))}</span><p>${esc(f.text)}</p>${f.ziele.length ? `<p class="m s num fz">${f.ziele.slice(0, 4).map(esc).join(', ')}${f.ziele.length > 4 ? ` und ${f.ziele.length - 4} weitere` : ''}</p>` : ''}<div class="hknopf"><button class="btn h" data-m="wtu" data-w="in_ordnung|${esc(f.geraet)}|${esc(f.id)}">Ist in Ordnung</button><button class="btn" data-m="wg" data-w="${esc(f.geraet)}">Genauer ansehen</button></div></div></section>`; };
// „Heute“, „Gestern“, davor Wochentag und Datum
const mTag = s => { const d = new Date(s), h = new Date(); return d.toDateString() == h.toDateString() ? 'Heute' : d.toDateString() == new Date(h - 864e5).toDateString() ? 'Gestern' : d.toLocaleDateString(LOC, { weekday: 'long', day: 'numeric', month: 'long' }); };
const mListe = l => [...Map.groupBy(l, e => mTag(e.zeit))].map(([t, x]) => `<h3 class="mtag">${t}</h3><ol class="mel">${x.map(mZeile).join('')}</ol>`).join('');
const MT = {
  neu: () => `${WA.offen.length ? `<div class="ein" style="padding-top:0"><h2>Auffällige Geräte</h2><p class="m">Auffällig heißt nicht gefährlich. Ein Update oder eine neue App reicht oft schon.</p>${WA.offen.map(mFund).join('')}</div>` : ''}
<div class="ein" style="padding-top:0">${WA.offen.length ? '<h2>Was war los</h2>' : ''}${MD.ereignisse.length ? `${mListe(MD.ereignisse)}<button class="btn rot" data-m="mleer" data-sicher="Alle löschen?" style="margin-top:16px">Alle Meldungen löschen</button>` : '<p class="m">Noch keine Meldung. Hier steht zum Beispiel, wenn ein neues Gerät ins Netz kommt, ein Kind mehr Zeit möchte oder eine Liste nicht lädt.</p>'}</div>`,
  wege: () => {
    const e = MD.einstellungen, b = e.bericht, v = e.vorwarnung, namen = l => esc(und(l.map(wname))) || 'niemanden', ein = e.mail.an || e.ntfy.an || e.webhook.an;
    return `<div class="ein" style="padding-top:0"><h2>Wohin die Meldungen gehen</h2><p class="m">Gesammelt wird alles hier. Verschickt wird nur, was du einrichtest.</p>${Object.keys(WEGE).map(wegZeile).join('')}${ein ? xsch('meldungen', 'mit_domains', 'Domains mitschicken', 'Ausgeschaltet steht in der Nachricht nur, dass etwas war. Welche Seite es betrifft, siehst du dann hier.') : ''}</div>
<div class="ein" style="padding-top:0"><h2>Worüber du etwas erfährst</h2><div class="ch" style="margin-top:10px">${MD.arten.map(a => `<button data-m="mart" data-w="${a.id}" aria-pressed="${!e.aus.includes(a.id)}">${esc(a.name)}</button>`).join('')}</div>
${xsch('meldungen', 'ruhe.an', 'Nachts nicht stören', 'Was in dieser Zeit passiert, kommt danach gesammelt.').replace('class="ez"', 'class="ez" style="border:0;margin-top:8px"')}${e.ruhe.an ? `<div class="zt">${xfeld('meldungen', 'ruhe.von', 'Ruhe von', 'type="time"')}<span>bis</span>${xfeld('meldungen', 'ruhe.bis', 'Ruhe bis', 'type="time"')}</div>` : ''}</div>
<div class="ein" style="padding-top:0">${auf('mber', 'Wochenbericht' + (b.an ? ': an' : ''), `<p class="m" style="margin-top:6px">Einmal in der Woche eine Übersicht, wie lange jeder am Gerät war und was am meisten genutzt wurde. Besuchte Seiten stehen nicht darin. Er geht an die Wege oben.</p>${xsch('meldungen', 'bericht.an', 'Wochenbericht schicken', '')}<div class="ab" style="margin-top:8px"><h3>Über wen</h3>${mZiele(b.ziele, 'mbz')}</div><div class="zt"><select class="feld" data-x="meldungen|bericht.tag" aria-label="Wochentag">${optl(TAGE.map((t, i) => [i, t]), b.tag)}</select><span>um</span>${xfeld('meldungen', 'bericht.uhrzeit', 'Uhrzeit', 'type="time"')}</div>`)}
${auf('mvor', 'Kinder vorwarnen' + (v.an ? ': an' : ''), `<p class="m" style="margin-top:6px">Schickt dem Kind selbst eine Nachricht, bevor seine Zeit abläuft. Meldungen für Eltern gehen nie dorthin.</p>${xsch('meldungen', 'vorwarnung.an', 'Vorwarnen', '')}${ez('Wie lange vorher', 'In Minuten, mehrere mit Komma getrennt.', `<input class="feld kurz" id="mschw" value="${esc(v.schwellen.join(', '))}" placeholder="10, 2" aria-label="Minuten vorher" inputmode="numeric" autocomplete="off">`)}${v.empfaenger.map(r => ez(namen(r.fuer), `${r.weg == 'ntfy' ? 'ntfy, Thema ' + esc(r.thema) : 'Webhook'}${r.an ? '' : ', ausgeschaltet'}${MD.wege['kind:' + r.id]?.fehler ? `<br><i class="p w"></i> ${esc(MD.wege['kind:' + r.id].fehler)}` : ''}`, `<button class="btn" data-m="weg" data-w="kind:${esc(r.id)}">Ändern</button>`)).join('')}<button class="btn" data-m="weg" data-w="kind:" style="margin-top:10px">Kind hinzufügen</button>`)}</div>`;
  },
  waechter: () => {
    const e = WA.einstellungen, l = D.filter(d => !d.neu && !SELBST(d)), chip = d => `<button data-m="wdabei" data-w="${esc(d.id)}" aria-pressed="${wGilt(d)}">${FI(d.sy, gfarbe(d))}${esc(d.name)}</button>`;
    return `<div class="ein" style="padding-top:0"><p class="m" style="max-width:72ch">Fernseher, Kameras oder Steckdosen fragen jeden Tag dieselben Ziele. Der Wächter lernt sie und sagt Bescheid, wenn plötzlich etwas anderes dazukommt. Er blockiert nichts von selbst, und es bleibt alles auf diesem Server.</p>${xsch('waechter', 'an', 'Geräte beobachten', '')}</div>
${e.an ? `<div class="ein" style="padding-top:0"><h2>Beobachtete Geräte</h2>${WA.geraete.filter(s => s.ueberwacht).map(s => { const d = ger(s.geraet); return d ? `<button class="rz wz ${wahl == 'w:' + d.id ? 'on' : ''}" data-m="wg" data-w="${esc(d.id)}"><span class="nm">${FT(d.sy, gfarbe(d))}<span><b>${esc(d.name)}</b><small>${wStand(s)}</small></span></span>${s.offen.length ? `<span class="s wauf">${zahlw(s.offen.length, 'Auffälligkeit', 'Auffälligkeiten')}</span>` : ''}</button>` : ''; }).join('') || '<p class="m" style="margin-top:6px">Noch keines. Sobald ein ausgewähltes Gerät etwas fragt, erscheint es hier.</p>'}
<h3 style="margin:22px 0 4px">Welche Geräte</h3><p class="m s" style="margin-bottom:8px">Fernseher, Smart Home, Drucker und Server sind von selbst dabei. Bei Handys und Computern gibt es ständig neue Ziele, dort meldet er oft zu viel.</p><div class="ch">${l.map(chip).join('') || '<span class="m">Benenne zuerst unter „Geräte“ ein Gerät.</span>'}</div>
${auf('werw', 'Erweitert', `${xwahl('waechter', 'lerntage', 'So lange lernt er', 'In dieser Zeit meldet er nichts.', mitListe([[3, '3 Tage'], [7, '1 Woche'], [14, '2 Wochen'], [30, '30 Tage']], e.lerntage, v => v + ' Tage'))}${xwahl('waechter', 'melden_ab', 'Ab wann er sich meldet', 'Alles darunter steht nur in der Liste.', Object.entries(STUFE))}${xwahl('waechter', 'meldungen_je_tag', 'Höchstens je Gerät und Tag', '', mitListe([[1, '1 Meldung'], [3, '3 Meldungen'], [10, '10 Meldungen']], e.meldungen_je_tag, v => v + ' Meldungen'))}`)}</div>` : ''}`;
  }
};
const mZiele = (l, m) => `<div class="ch">${[...S0.gruppen.map(g => ['g:' + g.id, esc(g.name)]), ...D.filter(d => !d.neu && !SELBST(d)).map(d => ['d:' + d.id, FI(d.sy, gfarbe(d)) + esc(d.name)])].map(([w, t]) => `<button ${m == 'fuer' ? 'data-viele="fuer" data-wert' : `data-m="${m}" data-w`}="${esc(w)}" aria-pressed="${l.includes(w)}">${t}</button>`).join('')}</div>`;

// Versandwege, eingerichtet wird rechts
const WEGE = { ntfy: ['Aufs Handy mit ntfy', 'phone', 'Kostenlose App, ohne Konto. Du wählst ein geheimes Thema und abonnierst es in der App.'], mail: ['Per E-Mail', 'mail', 'Über den Postausgang deines Anbieters.'], webhook: ['An ein anderes Programm', 'code', 'Zum Beispiel Home Assistant, über einen Webhook.'] };
const wegFertig = w => { const e = MD.einstellungen; return w == 'ntfy' ? e.ntfy.thema : w == 'mail' ? e.mail.server && e.mail.empfaenger.length : e.webhook.adresse; };
const wegZeile = w => {
  const [t, , x] = WEGE[w], s = MD.wege[w] || {}, da = wegFertig(w), f = zeitp(s.fehler_zeit), g = zeitp(s.erfolg);
  return ez(t, !da ? x : s.fehler && (!g || f > g) ? `<i class="p w"></i> &nbsp;${esc(s.fehler)}${s.wartend ? ` ${zahlw(s.wartend, 'Meldung wartet', 'Meldungen warten')}.` : ''}` : !s.an ? 'Ausgeschaltet' : g ? 'Zuletzt geklappt ' + wann1(g) : 'Eingeschaltet, noch nichts verschickt', `<div class="kn"><button class="btn" data-m="weg" data-w="${w}">${da ? 'Ändern' : 'Einrichten'}</button>${da ? sw(s.an, 'xan', `meldungen|${w}.an`, t) : ''}</div>`);
};
const wf = (id, t, w, ph = '', a = '') => `<label class="lab">${t}<input class="feld" id="${id}" value="${esc(w)}" placeholder="${esc(ph)}" autocomplete="off" spellcheck="false" ${a}></label>`;
const wegForm = () => {
  const w = wahl.slice(4), kind = w.startsWith('kind:'), e = MD.einstellungen, r = kind ? e.vorwarnung.empfaenger.find(x => x.id == w.slice(5)) || { id: '', an: true, fuer: [], weg: 'ntfy', adresse: 'https://ntfy.sh', thema: '' } : null, art = kind ? mKi.art || r.weg : w, da = MD.wege[w]?.hinterlegt, x = kind ? r : e[w];
  const geheim = (t, h) => `${wf('wgeh', t + (da ? ', leer lassen zum Behalten' : ''), '', '', 'type="password"').replace('autocomplete="off"', 'autocomplete="new-password"')}<p class="m s" style="margin:-6px 0 16px">${h}</p>`;
  const F = {
    ntfy: () => `<ol class="schritte" style="margin-top:0"><li>Installiere die App „ntfy“ auf dem Handy.</li><li>Denk dir ein Thema aus, das niemand errät. Wer es kennt, liest mit.</li><li>Abonniere es in der App und trage es hier ein.</li></ol>${wf('wthema', 'Thema', x.thema, 'familie-x7k2p9')}${auf('wntfy', 'Eigener ntfy-Server', `<div style="margin-top:8px">${wf('wadr', 'Adresse', x.adresse, 'https://ntfy.sh')}${geheim('Zugangstoken, freiwillig', 'Er gilt nur für diese Adresse.')}</div>`)}`,
    webhook: () => `${wf('wadr', 'Adresse', art == (kind ? r.weg : art) ? x.adresse : '', 'https://homeassistant.home/api/webhook/…')}${geheim('Geheimnis, freiwillig', 'Es geht als Bearer-Token mit. Gehört es in die Adresse, schreib dort {geheim} an die passende Stelle.')}`,
    mail: () => `<div class="paar">${wf('wserver', 'Postausgangsserver', x.server, 'mail.beispiel.de')}${wf('wport', 'Port', x.port, '465', 'inputmode="numeric"')}</div><label class="lab">Verschlüsselung<select class="feld" id="wsich">${optl([['tls', 'TLS, meist Port 465'], ['starttls', 'STARTTLS, meist Port 587']], x.sicherheit)}</select></label>${wf('wben', 'Benutzername', x.benutzer)}${geheim('Passwort', 'Viele Anbieter verlangen dafür ein eigenes App-Passwort.')}${wf('wvon', 'Absender', x.von, 'blocker@beispiel.de')}${wf('wan', 'Empfänger, mehrere mit Komma getrennt', x.empfaenger.join(', '), 'du@beispiel.de')}`
  };
  return `<div class="kd" data-form>${FT(kind ? 'clock' : WEGE[w][1], 'var(--c1)')}<div><h2>${kind ? r.id ? 'Vorwarnung ändern' : 'Kind vorwarnen' : WEGE[w][0]}</h2></div>${zu}</div>${kind ? `<div class="ab"><h3>Für wen</h3>${mZiele(mKi.fuer || r.fuer, 'fuer')}</div><label class="lab">Wie<select class="feld" id="wkart">${optl([['ntfy', 'Aufs Handy mit ntfy'], ['webhook', 'An ein anderes Programm']], art)}</select></label>` : ''}${F[art]()}${fehlz()}
<div class="zeile" style="margin-top:16px"><button class="btn h" data-m="wegsp" data-w="${esc(w)}">Speichern</button>${kind && r.id ? `<button class="btn rot" style="flex:none" data-m="wegweg" data-w="${esc(r.id)}" data-sicher="Wirklich entfernen?">Entfernen</button>` : ''}</div><button class="btn" data-m="wegtest" data-w="${esc(w)}" style="width:100%;margin-top:9px">Speichern und Testnachricht schicken</button>`;
};
async function wegSpeichern(w) {
  const v = id => $('#' + id)?.value.trim() ?? '', e = MD.einstellungen, geh = $('#wgeh')?.value || '';
  if (w.startsWith('kind:')) {
    const l = structuredClone(e.vorwarnung.empfaenger), art = $('#wkart').value, id = w.slice(5) || 'k' + Math.random().toString(36).slice(2, 10), i = l.findIndex(x => x.id == id);
    const neu = { id, an: true, fuer: viele('fuer'), weg: art, adresse: v('wadr'), thema: art == 'ntfy' ? v('wthema') : '' };
    if (!neu.fuer.length) throw new Error('Wähle, für wen die Vorwarnung ist.');
    i < 0 ? l.push(neu) : l[i] = neu;
    await api('PUT', 'meldungen', { vorwarnung: { empfaenger: l } }); w = 'kind:' + id;
  } else await api('PUT', 'meldungen', { [w]: w == 'ntfy' ? { an: true, adresse: v('wadr'), thema: v('wthema') } : w == 'webhook' ? { an: true, adresse: v('wadr') } : { an: true, server: v('wserver'), port: +v('wport'), sicherheit: v('wsich'), benutzer: v('wben'), von: v('wvon'), empfaenger: v('wan').split(',').map(x => x.trim()).filter(Boolean) } });
  if (geh) await api('PUT', `meldungen/${enc(w)}/geheimnis`, { wert: geh });
  await XL.meldungen(); return w;
}

// Wächter
const WFEST = ['tv', 'cam', 'bell', 'bulb', 'temp', 'robo', 'print', 'disk', 'server'];
const wVonSelbst = d => WFEST.includes(d.symbol && d.symbol != 'globe' ? d.symbol : d.erkannt?.art);
const wGilt = d => { const e = WA.einstellungen; return !e.geraete_ohne.includes(d.id) && (wVonSelbst(d) || e.geraete_mit.includes(d.id)); };
const wStand = s => s.lernt ? `Lernt noch, ${z(s.bisher)} von ${z(s.noetig)} Tagen` : 'Kennt seine Gewohnheiten';
async function wHole(id) { try { WG = await api('GET', 'waechter/' + enc(id)); } catch { WG = { geraet: id, leer: true, offen: [], ziele: [] }; } if (wahl == 'w:' + id) rand(); }
const wRand = () => {
  const id = wahl.slice(2), d = ger(id), kopf = `<div class="kd">${FT(d?.sy || 'bell', d ? gfarbe(d) : 'var(--c1)')}<div><h2>${esc(gname(id))}</h2><span class="m">Was der Wächter weiß</span></div>${zu}</div>`;
  if (WG?.geraet != id) return kopf + '<p class="m">Wird geladen …</p>';
  if (WG.leer) return kopf + '<p class="m">Noch nichts. Sobald das Gerät etwas fragt, lernt der Wächter mit.</p>';
  const s = WG, ziel = (x, r) => `<div class="wzl"><span class="cut num" title="${esc(x)}">${esc(x)}</span>${r}</div>`, ki = S0.ki && S0.ki_einstellung.waechter;
  return `${kopf}${s.offen.map(f => `<div class="satz2 wfu"><b>${esc(f.titel)}</b><p class="s">${STUFE[f.stufe]}, zuletzt ${wann1(new Date(f.zuletzt))}</p><p>${esc(f.text)}</p>${f.ziele.map(x => ziel(x, `<button class="lk" data-m="wblock" data-w="${esc(x)}">Blockieren</button>`)).join('')}${mKi[f.id] ? `<div class="erk"><div class="q2">${I('spark')}Einordnung der KI</div><p>${esc(mKi[f.id])}</p></div>` : ki ? `<button class="btn" data-m="wki" data-w="${esc(f.id)}">${I('spark')}Von der KI einordnen lassen</button>` : ''}<div class="zeile" style="margin-top:12px"><button class="btn h" data-m="wtu" data-w="in_ordnung|${esc(id)}|${esc(f.id)}">Ist in Ordnung</button><button class="btn" data-m="wtu" data-w="verwerfen|${esc(id)}|${esc(f.id)}">Nur schließen</button></div><p class="m s" style="margin-top:8px">„Ist in Ordnung“ merkt er sich dauerhaft. Nach „Nur schließen“ meldet er es beim nächsten Mal wieder.</p></div>`).join('')}
<div class="ab"><h3>Stand</h3><p>${s.lernt ? `Er lernt noch: an ${z(s.bisher)} von ${z(s.noetig)} nötigen Tagen war das Gerät schon aktiv. Bis dahin meldet er nichts.` : `Gelernt ist es seit ${zeitp(s.fertig)?.toLocaleDateString(LOC) || 'heute'}. Üblich sind im Schnitt ${zahlw(s.schnitt, 'Anfrage', 'Anfragen')} in der Stunde, höchstens ${z(s.hoechstens)}.`}</p>${s.vielfaeltig ? '<p class="hold" style="margin-top:8px">Dieses Gerät fragt sehr viele verschiedene Ziele. Neue meldet er deshalb nicht einzeln.</p>' : ''}${s.verschwiegen ? `<p class="m s" style="margin-top:6px">Heute hat er ${zahlw(s.verschwiegen, 'weitere Auffälligkeit', 'weitere Auffälligkeiten')} nicht mehr gemeldet, um dich nicht zu überhäufen.</p>` : ''}${s.ueberwacht ? '' : '<p class="hold" style="margin-top:8px">Gerade wird es nicht beobachtet.</p>'}</div>
<div class="ab"><h3>Gewohnte Ziele</h3>${s.ziele.slice(0, 8).map(x => wZiel(x, ziel)).join('') || '<p class="m">Noch keine.</p>'}${s.ziele.length > 8 ? auf('wziele', `Alle ${s.ziele.length} zeigen`, s.ziele.slice(8, 200).map(x => wZiel(x, ziel)).join('')) : ''}</div><button class="btn" data-m="wtu" data-w="neu_lernen|${esc(id)}|" data-sicher="Alles vergessen?" style="width:100%">Noch einmal von vorn lernen</button>`;
};
const wZiel = (x, ziel) => ziel(x.domain, `<span class="m s num">${x.blockiert ? 'blockiert' : x.neu ? 'neu' : z(x.anzahl)}</span><button class="lk" data-m="wtu" data-w="vergessen|${esc(WG.geraet)}|${esc(x.domain)}" aria-label="${esc(x.domain)} vergessen">Vergessen</button>`);

const meldRand = () => {
  if (wahl?.startsWith?.('w:')) return wRand();
  if (wahl?.startsWith?.('weg:') && MD) return wegForm();
  if (wahl && ger(wahl)) return geraetRand();
  return { neu: '<h2>Was hier steht</h2><p class="m" style="margin-top:6px">Der Server hält fest, was dich interessieren könnte. Die Zahl am Menüpunkt zählt, was du noch nicht gesehen hast, und Auffälligkeiten, die noch offen sind.</p>', wege: '<h2>Unterwegs Bescheid wissen</h2><p class="m" style="margin-top:6px">Am schnellsten geht es mit der App „ntfy“. Bei ntfy.sh und bei E-Mail liegt die Nachricht kurz auf fremden Servern, deshalb stehen Domains nur auf Wunsch darin.</p>', waechter: '<h2>Wie er arbeitet</h2><p class="m" style="margin-top:6px">Er sieht nur, welche Domains ein Gerät fragt und wie oft. Tippe ein Gerät an, um seine gewohnten Ziele zu sehen.</p>' }[mT];
};
const meldSeite = () => `<div class="titel"><h1>Meldungen</h1><div class="seg">${[['neu', 'Eingang'], ['wege', 'Benachrichtigen'], ['waechter', 'Wächter']].map(x => `<button data-m="mtab" data-w="${x[0]}" class="${mT == x[0] ? 'on' : ''}" aria-pressed="${mT == x[0]}">${x[1]}</button>`).join('')}</div></div>${MD && WA ? MT[mT]() : '<p class="m rahmen">Wird geladen …</p>'}`;

// Betrugsschutz und Schutz des Heimnetzes, oben in den Einstellungen
const betrugTeil = () => {
  xfrisch('betrug'); if (!BT) return laedt;
  const e = BT.einstellungen, q = BT.quellen || [], n = q.reduce((a, x) => a + x.domains, 0), f = q.find(x => x.fehler), g = zeitp(q[0]?.geladen);
  return `${xwahl('betrug', 'aehnlich', 'Nachgemachte Seiten', 'Erkennt Adressen, die Banken, Paketdiensten oder Shops zum Verwechseln ähnlich sehen.', mitListe([['blockieren', 'Blockieren'], ['aus', 'Nicht beachten']], e.aehnlich, () => 'Nur vormerken'))}${xwahl('betrug', 'neu', 'Ganz neue Adressen', `Betrüger nutzen oft Domains, die erst wenige Tage alt sind.${e.neu == 'aus' ? '' : f ? ` <span class="wauf">Die Liste ließ sich nicht laden: ${esc(f.fehler)}</span>` : g ? ` Bekannt sind ${z(n)}, geladen ${wann1(g)}.` : ' Die Liste wird gerade geladen.'}`, [['aehnlich', 'Nur bei Verdacht blockieren'], ['immer', 'Immer blockieren'], ['aus', 'Nicht beachten']])}${e.neu == 'immer' ? '<p class="hold">So gehen auch harmlose neue Seiten ein paar Tage lang nicht.</p>' : ''}${schalter('dns.heimschutz', 'Heimnetz abschirmen', 'Eine Seite aus dem Internet darf nicht auf Geräte bei dir zu Hause zeigen. Brauchst du das für eine eigene Domain, erlaube sie unter „Regeln“.')}
${auf('baus', 'Ausnahmen' + (e.ausnahmen.length ? ` (${e.ausnahmen.length})` : ''), `<p class="m s">Diese Domains prüft der Betrugsschutz nie, samt allem davor.</p>${e.ausnahmen.map((d, i) => ez(esc(d), '', `<button class="btn rot" data-m="baus" data-w="${i}">Entfernen</button>`)).join('')}<div class="zweier ein1"><label class="lab">Domain<input class="feld" id="bausn" placeholder="beispiel.de" autocomplete="off" spellcheck="false"></label><button class="btn" data-m="baus" data-w="">Hinzufügen</button></div>`)}`;
};

const XM = {
  mtab: w => { mT = w; wahl = null; $('#seite').classList.remove('auf'); gelesen(); alles(); $('#haupt').scrollTop = 0; },
  xan: w => { const [q, p] = w.split('|'); xsetze(q, p, !xhol(q, p)); },
  mleer: () => tu(async () => { await api('DELETE', 'meldungen'); await XL.meldungen(); }, 'Alle Meldungen gelöscht'),
  mart: w => { const l = MD.einstellungen.aus; xsetze('meldungen', 'aus', l.includes(w) ? l.filter(x => x != w) : [...l, w]); },
  mbz: w => { const l = MD.einstellungen.bericht.ziele; xsetze('meldungen', 'bericht.ziele', l.includes(w) ? l.filter(x => x != w) : [...l, w]); },
  weg: w => { mKi.art = mKi.fuer = undefined; waehle('weg:' + w); },
  wegsp: w => inForm(() => wegSpeichern(w), 'Gespeichert und eingeschaltet'),
  async wegtest(w, b) {
    const t = b.textContent; b.disabled = true; b.textContent = 'Schickt …'; $('#seite .fehl')?.remove();
    try { const x = await wegSpeichern(w); if (wahl == 'weg:' + w) wahl = 'weg:' + x; await api('POST', `meldungen/${enc(x)}/test`); await XL.meldungen(); alles(); sag('Verschickt. Kommt sie an, ist alles eingerichtet.'); return; }
    catch (e) { if (!e.message) return; const p = document.createElement('p'); p.className = 'fehl'; p.setAttribute('role', 'alert'); p.textContent = e.message; $('#seite .zeile')?.before(p); p.scrollIntoView({ block: 'nearest' }); }
    b.disabled = false; b.textContent = t;
  },
  wegweg: w => inForm(async () => { await api('PUT', 'meldungen', { vorwarnung: { empfaenger: MD.einstellungen.vorwarnung.empfaenger.filter(x => x.id != w) } }); await XL.meldungen(); }, 'Entfernt'),
  wg: w => { WG = null; if (seite != 'meld') { mT = 'waechter'; geh('meld', 'w:' + w); } else waehle('w:' + w); wHole(w); },
  wtu: w => {
    const [a, id, x] = w.split('|');
    tu(async () => { await api('POST', 'waechter/' + enc(id), { aktion: a, fund: x, domain: x }); await XL.waechter(); if (wahl == 'w:' + id) await wHole(id); }, { in_ordnung: 'Gemerkt, das meldet er nicht mehr', verwerfen: 'Geschlossen', vergessen: x + ' gilt wieder als neu', neu_lernen: 'Er lernt jetzt von vorn' }[a]);
  },
  wblock: w => neueRegel({ art: 'dom', dom: w, wer: ['d:' + WG.geraet] }),
  async wki(w, b) { b.disabled = true; b.textContent = 'Denkt nach …'; const id = WG.geraet; try { mKi[w] = (await api('POST', `waechter/${enc(id)}/erklaeren`, { fund: w })).antwort; } catch (e) { schlecht(e.message); } if (wahl == 'w:' + id) rand(); },
  wdabei: w => {
    const d = ger(w), e = WA.einstellungen, an = !wGilt(d), ohne = e.geraete_ohne.filter(x => x != w), mit = e.geraete_mit.filter(x => x != w);
    if (an != wVonSelbst(d)) (an ? mit : ohne).push(w);
    tu(async () => { await api('PUT', 'waechter', { geraete_ohne: ohne, geraete_mit: mit }); await XL.waechter(); }, d.name + (an ? ' wird beobachtet' : ' wird nicht mehr beobachtet'));
  },
  baus: w => { const l = [...BT.einstellungen.ausnahmen]; if (w === '') { const d = $('#bausn').value.trim().toLowerCase(); if (!d) return; l.push(d); } else l.splice(+w, 1); xsetze('betrug', 'ausnahmen', l, w === '' ? 'Ausnahme hinzugefügt' : 'Entfernt'); }
};
document.addEventListener('change', e => {
  if (e.target.id == 'mschw') xsetze('meldungen', 'vorwarnung.schwellen', e.target.value.split(',').map(x => parseInt(x, 10)).filter(x => x > 0), undefined, e.target);
  if (e.target.id == 'wkart') { mKi.fuer = viele('fuer'); mKi.art = e.target.value; rand(); }
});
