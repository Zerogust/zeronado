'use strict';
// Einmalcode beim Anmelden, Schutz-Check, Geräte mit wechselnder Adresse und
// bekannte Stolperfallen. Bausteine aus mehr.js nur innerhalb von Funktionen.

// Einmalcode im eigenen Konto
let EC = null, ecS = null, ecF = '';
const ecNeu = () => { if (wahl == 'konto') { const s = $('#seite'), t = s.scrollTop; rand(); s.scrollTop = t; } };
async function ecHole() { try { EC = await api('GET', 'einmalcode'); } catch { return; } ecNeu(); }
const ecPw = '<label class="lab">Dein Passwort<input class="feld" id="ecpw" type="password" autocomplete="current-password"></label>', ecCode = t => `<label class="lab">${t}<input class="feld" id="eccode" inputmode="numeric" autocomplete="one-time-code" spellcheck="false"></label>`;
const ecTeil = () => {
  if (!EC) return '';
  const kopf = '<h3 style="margin-bottom:6px">Einmalcode beim Anmelden</h3>', f = ecF ? `<p class="fehl" role="alert">${esc(ecF)}</p>` : '';
  const x = ecS?.codes ? `<p>Schreib dir diese Notfallcodes auf. Jeder ersetzt einmal den Code, falls das Handy weg ist. Sie werden nur jetzt gezeigt.</p><ul class="notf num">${ecS.codes.map(c => `<li>${esc(c)}</li>`).join('')}</ul><div class="zeile"><button type="button" class="btn" data-m="kop" data-w="${esc(ecS.codes.join('\n'))}">Kopieren</button><button type="button" class="btn h" data-m="ecfertig">Habe ich notiert</button></div>`
    : ecS?.qr ? `<ol class="schritte"><li>Öffne auf dem Handy eine App für Einmalcodes, zum Beispiel Aegis, 2FAS oder den Google Authenticator.</li><li>Scanne dort dieses Bild.</li><li>Tippe den Code ein, den die App anzeigt.</li></ol><div class="qr">${ecS.qr}</div>${auf('ecgeh', 'Geht das Scannen nicht?', `<p class="m s">Trage diesen Schlüssel in der App ein:</p>${kopBox(ecS.geheimnis, 'Schlüssel')}`)}<div style="margin-top:14px">${ecCode('Code aus der App')}</div>${f}<div class="zeile"><button class="btn h">Einschalten</button><button type="button" class="btn" data-m="ecfertig">Abbrechen</button></div>`
    : EC.an ? `<p class="m" style="margin-bottom:12px"><i class="p"></i> &nbsp;Eingeschaltet. ${EC.notfallcodes ? 'Du hast noch ' + zahlw(EC.notfallcodes, 'Notfallcode', 'Notfallcodes') + '.' : 'Du hast keine Notfallcodes mehr, erzeuge dir neue.'}</p>${ecS?.tun ? `${ecPw}${ecCode('Code aus der App oder ein Notfallcode')}${f}<div class="zeile"><button class="btn h">${ecS.tun == 'aus' ? 'Ausschalten' : 'Codes erzeugen'}</button><button type="button" class="btn" data-m="ecfertig">Abbrechen</button></div>` : '<div class="zeile"><button type="button" class="btn" data-m="ectun" data-w="notfallcodes">Neue Notfallcodes</button><button type="button" class="btn rot" data-m="ectun" data-w="aus">Ausschalten</button></div>'}`
    : `<p class="m" style="margin-bottom:12px">Zum Anmelden brauchst du dann außer dem Passwort einen Code aus einer App auf deinem Handy.</p>${ecS?.tun ? `${ecPw}${f}<div class="zeile"><button class="btn h">Weiter</button><button type="button" class="btn" data-m="ecfertig">Abbrechen</button></div>` : '<button type="button" class="btn" data-m="ectun" data-w="an" style="width:100%">Einrichten</button>'}`;
  return `<form id="ecform" class="ecf">${kopf}${x}</form>`;
};
document.addEventListener('submit', async e => {
  if (e.target.id != 'ecform') return;
  e.preventDefault(); const b = $('#ecform .btn.h'), pw = $('#ecpw')?.value, code = $('#eccode')?.value.trim(); b.disabled = true; ecF = '';
  try {
    if (ecS.qr) { ecS = { codes: (await api('POST', 'einmalcode/bestaetigen', { code })).notfallcodes }; }
    else if (ecS.tun == 'an') ecS = await api('POST', 'einmalcode', { passwort: pw });
    else if (ecS.tun == 'aus') { await api('POST', 'einmalcode/aus', { passwort: pw, code }); ecS = null; sag('Der Einmalcode ist ausgeschaltet'); }
    else ecS = { codes: (await api('POST', 'einmalcode/notfallcodes', { passwort: pw, code })).notfallcodes };
    EC = await api('GET', 'einmalcode');
  } catch (x) { ecF = x.message; }
  ecNeu(); $('#ecform .fehl')?.scrollIntoView({ block: 'nearest' }); $('#eccode,#ecpw')?.focus();
});

// Schutz-Check: Der Browser ruft Namen ab, die es nur beim Blocker gibt.
let SC = null, CK = null, GV = [];
const CKHIN = 'Der Schutz-Check erkennt nur, ob ein Gerät den Blocker fragt. Er verhindert nicht, dass es ihn umgeht.';
const CKW = { geschuetzt: ['', 'ok', 'Geschützt'], vermutlich_vorbei: ['w', 'x', 'Geht vermutlich am Blocker vorbei'], unbekannt: ['g', 'clock', 'Noch unklar'] };
const ckUrteil = u => { const [p, , t] = CKW[u.zustand] || CKW.unbekannt; return `<p class="hst ${p || 'o'}"><i class="p ${p}"></i>${t}</p><p style="margin-top:6px">${esc(u.satz)}</p>`; };
const ckRat = u => u.rat?.length ? `<ul class="rat">${u.rat.map(r => `<li>${esc(r)}</li>`).join('')}</ul>` : '';
const checkRand = () => `<div class="kd">${FT('shield', 'var(--c1)')}<div><h2>Schutz-Check</h2><span class="m">Für den Browser, den du gerade benutzt</span></div>${zu}</div>${!CK ? '<p style="margin-bottom:16px">Dein Browser fragt gleich nach zwei Namen, die nur dieser Server kennt. Kommen sie hier an, bist du geschützt.</p><button class="btn h" data-m="check" style="width:100%">Jetzt prüfen</button>' : CK.laeuft ? '<p class="m" role="status">Prüft, das dauert ein paar Sekunden …</p>' : CK.f ? `<p class="fehl" role="alert">${esc(CK.f)}</p><button class="btn" data-m="check" style="width:100%">Noch einmal prüfen</button>` : `<div class="satz2" role="status">${ckUrteil(CK.urteil)}</div>${CK.urteil.rat?.length ? `<div class="ab"><h3>${CK.urteil.zustand == 'geschuetzt' ? 'Gut zu wissen' : 'Das kannst du tun'}</h3>${ckRat(CK.urteil)}</div>` : ''}<button class="btn" data-m="check" style="width:100%">Noch einmal prüfen</button>`}<p class="m s" style="margin-top:16px">${CKHIN}</p>`;
async function checkLauf() {
  if (CK?.laeuft) return;
  CK = { laeuft: true }; if (wahl == 'check') rand();
  let gesperrt = false; const zu1 = e => { if (/schutzcheck/.test(e.blockedURI)) gesperrt = true; }, warte = ms => new Promise(r => setTimeout(r, ms));
  document.addEventListener('securitypolicyviolation', zu1);
  try {
    const t = await api('POST', 'schutzcheck'), ende = Date.now() + (t.wartezeit + 8) * 1000;
    // Die Abrufe scheitern immer. Es zählt nur, ob die Frage nach dem Namen hier ankommt.
    await Promise.race([Promise.all(t.namen.map(n => fetch(location.protocol + '//' + n, { mode: 'no-cors', cache: 'no-store' }).catch(() => { }))), warte(4000)]);
    let r; do { r = await api('GET', `schutzcheck/${enc(t.token)}?abgerufen=${gesperrt ? 0 : 1}`); if (r.laeuft) await warte(1000); } while (r.laeuft && Date.now() < ende);
    CK = r;
  } catch (e) { CK = { f: e.message || 'Der Test ließ sich nicht starten.' }; }
  document.removeEventListener('securitypolicyviolation', zu1);
  if (!S0) return; if (admin()) await ladeCheck(); if (wahl == 'check') rand();
}
async function ladeCheck() {
  if (!S0 || !admin()) return;
  try { [SC, GV] = await Promise.all([api('GET', 'schutzcheck'), api('GET', 'geraete/vorschlaege').then(x => x.vorschlaege)]); } catch { /* der große Abruf meldet Störungen */ }
}
const ladeSchutz = () => ladeCheck().then(() => { if (S0 && seite == 'geraete' && !beschaeftigt()) alles(); });
setInterval(() => { if (S0 && !document.hidden && !$('#app').hidden) ladeCheck(); }, 60000);
const vorbei = d => SC?.geraete[d.id]?.zustand == 'vermutlich_vorbei';
const ckGeraet = d => { const u = admin() && SC?.geraete[d.id]; return u ? `<div class="ab"><h3>Fragt das Gerät hier nach?</h3>${ckUrteil(u)}${u.zustand == 'vermutlich_vorbei' ? ckRat(u) : u.zustand == 'unbekannt' && u.rat?.length ? `<p class="m s" style="margin-top:4px">${esc(u.rat[0])}</p>` : ''}<p class="m s" style="margin-top:6px">${esc(SC.hinweis)}</p></div>` : ''; };
const ckSteht = w => D.filter(vorbei).slice(0, 3).forEach(d => w(1, 'shield', esc(d.name), 'Geht vermutlich am Blocker vorbei.', `<button class="lk" data-m="gzeig" data-w="${esc(d.id)}">Ansehen</button>`));

// Handys wechseln ihre Adresse. Der Server fragt nach, statt zu raten.
const gvTeil = () => !admin() || !GV.length ? '' : `<div class="gv">${GV.slice(0, 3).map(v => `<div>${FT(ger(v.geraet)?.sy || 'phone', 'var(--c1)')}<div><b>Ist „${esc(v.name || v.mac)}“ auch ${esc(v.geraet_name)}?</b><p class="m s">${esc(v.grund)} ${{ 3: 'Das ist wahrscheinlich.', 2: 'Das ist gut möglich.' }[v.sicher] || 'Das ist nur eine Vermutung.'}</p></div><div class="kn"><button class="btn h" data-m="gvja" data-w="${esc(v.geraet)}|${esc(v.mac)}|1">Ja, dasselbe</button><button class="btn" data-m="gvja" data-w="${esc(v.geraet)}|${esc(v.mac)}|">Nein</button></div></div>`).join('')}</div>`;

// Dienste, die mit Blocklisten erfahrungsgemäß haken
let SF = null;
async function sfHole(id) { SF = null; try { const x = await api('GET', 'stolperfallen?geraet=' + enc(id)); SF = { id, l: x.vorschlaege }; } catch { return; } if (wahl == 'p:' + id && SF.l.length) kNeuZeichnen(); }
const sfKarte = (v, darf) => `<div class="sf"><b>${esc(v.name)}</b><p>${esc(v.ohne)}</p>${auf('sf' + v.id, 'Was die Freigabe durchlässt', `<p class="m s">${esc(v.tracking)}</p>${v.hinweis ? `<p class="m s" style="margin-top:6px">${esc(v.hinweis)}</p>` : ''}<p class="m s num" style="margin-top:6px;overflow-wrap:anywhere">${v.domains.map(esc).join(', ')}</p>`)}<button class="btn" data-m="sffrei" data-w="${esc(v.id)}" ${darf ? '' : 'disabled'}>Freigeben</button></div>`;
const sfTeil = (d, darf) => {
  if (SF?.id != d.id || !SF.l.length) return '';
  const g = SF.l.filter(v => !v.breit), b = SF.l.filter(v => v.breit);
  return `<div class="ab">${g.length ? `<h3>Kommt dir das bekannt vor?</h3><p class="m s" style="margin-bottom:8px">Auf diesem Gerät wurde in der letzten halben Stunde etwas blockiert, das diese Dienste brauchen.</p>${g.map(v => sfKarte(v, darf)).join('')}` : ''}${b.length ? auf('sfbreit', g.length ? 'Weitere Möglichkeiten' : 'Bekannte Ursachen ansehen', `<p class="m s" style="margin:6px 0 8px">Diese Domains stecken in sehr vielen Seiten. Gib sie nur frei, wenn sonst nichts hilft.</p>${b.map(v => sfKarte(v, darf)).join('')}`) : ''}</div>`;
};

const SM = {
  ectun: w => { ecS = { tun: w }; ecF = ''; ecNeu(); $('#ecpw')?.focus(); },
  ecfertig: () => { ecS = null; ecF = ''; ecNeu(); },
  ecreset: w => inForm(() => api('DELETE', `benutzer/${enc(w)}/einmalcode`), 'Einmalcode zurückgesetzt, alle Anmeldungen des Kontos sind beendet'),
  checkauf: () => { CK = CK?.laeuft ? CK : null; waehle('check'); },
  check: checkLauf,
  gzeig: w => geh('geraete', w),
  gvja: w => { const [id, mac, ja] = w.split('|'); tu(async () => { await api('POST', `geraete/${enc(id)}/mac`, { mac, gehoert: !!ja }); await ladeCheck(); }, ja ? 'Zugeordnet, die Regeln gelten jetzt auch dort' : 'Gemerkt, das sind zwei Geräte'); },
  sffrei: w => { const d = ger(wahl.slice(2)), v = SF.l.find(x => x.id == w), alle = !!d.neu || prAlle; tu(async () => { await api('POST', `probe/${enc(d.id)}/frei`, { domains: v.domains, alle }); SF = null; PR = null; schliesse(); }, `Für ${alle ? 'alle Geräte' : d.name} freigegeben. Lade die Seite oder App dort neu.`); }
};
