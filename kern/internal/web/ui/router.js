'use strict';
// Router einrichten: erkennt den Router, zeigt die Schritte und prüft am Ende,
// ob Geräte hier nachfragen. Steht auf der Seite „Netzwerk“ und am Ende der
// Ersteinrichtung.
let RT = null, rtLaedt = false, rtWahl = null, rtOffen = null, rtFehl = '';
const rtZeig = () => AS ? asZeig() : alles();
async function rtHole() {
  if (rtLaedt) return; rtLaedt = true; rtFehl = '';
  try { RT = await api('GET', 'router'); if (!NW) NW = await api('GET', 'netzwerk'); if (rtWahl === null) rtWahl = RT.passend.length == 1 ? RT.passend[0] : ''; }
  catch (e) { rtFehl = e.message || 'Die Router-Hilfe ließ sich nicht laden.'; }
  rtLaedt = false; if (S0 && (AS || seite == 'netz' && !form)) rtZeig();
}
// Mit zweitem Server gehört nur die gemeinsame Adresse in den Router.
const rtIPs = () => { const e = typeof HA == 'object' && HA?.gemeinsam?.einstellungen, l = e?.an ? [e.adresse] : gefunden().map(n => n.ip); return [...new Set(l.filter(Boolean))]; };
const rtGeraete = () => Object.keys(heute?.geraete || {}).filter(id => !SELBST({ id })).length;
const rtListe = l => `<ol class="schritte">${l.map(x => `<li>${esc(x)}</li>`).join('')}</ol>`;
const rtBefehle = l => { const ip = rtIPs()[0] || location.hostname, n = gefunden().find(x => x.ip == ip) || gefunden()[0]; return (l || []).map(b => kopBox(b.replaceAll('{ip}', ip).replaceAll('{netz}', n?.bereich || '192.168.1.0/24'), 'Befehl')).join(''); };
function rtSchritte() {
  if (rtFehl) return `<p class="fehl" role="alert">${esc(rtFehl)}</p><button class="btn" data-m="rtneu">Noch einmal prüfen</button>`;
  if (!RT) { rtHole(); return '<p class="m">Wird geladen …</p>'; }
  const a = RT.anleitungen.find(x => x.id == rtWahl), ip = rtIPs(), n = rtGeraete(), opt = l => l.map(x => `<option value="${x.id}" ${x.id == rtWahl ? 'selected' : ''}>${esc(x.name)}</option>`).join('');
  const nah = RT.anleitungen.filter(x => RT.passend.includes(x.id)), rest = RT.anleitungen.filter(x => !RT.passend.includes(x.id));
  return `<h3>Schritt 1: Welchen Router hast du?</h3>${RT.hersteller && nah.length ? `<p class="m s">Erkannt wurde ein Gerät von ${esc(RT.hersteller)}.</p>` : ''}
<select class="feld rtw" id="rtw" aria-label="Router auswählen"><option value="">Bitte auswählen</option>${nah.length ? `<optgroup label="Wahrscheinlich deiner">${opt(nah)}</optgroup><optgroup label="Alle anderen">${opt(rest)}</optgroup>` : opt(rest)}</select>
<p class="m s" style="margin-top:8px;max-width:72ch">Hast du zwei Router hintereinander, zählt der, mit dem deine Geräte verbunden sind. Den vom Internetanbieter lässt du, wie er ist.</p>
${!a ? '' : `<h3>Schritt 2: So geht es</h3>${a.vorab ? `<p style="max-width:72ch">${esc(a.vorab)}</p>` : ''}${a.dhcp ? '' : `<p class="m s">Diese Adresse gehört in den Router</p>${(ip.length ? ip : [location.hostname]).map(x => kopBox(x, 'Adresse für den Router')).join('')}`}
<p class="m s" style="max-width:72ch">${a.dhcp ? 'Dieser Server braucht dafür eine feste Adresse, die direkt bei ihm eingestellt ist. Vom Router bekommt er danach keine mehr.' : 'Der Server muss diese Adresse immer behalten. Vergib sie ihm im Router fest, falls du das noch nicht getan hast.'}</p>${rtListe(a.schritte)}${rtBefehle(a.befehle)}
${a.dhcp ? `<h4>Jetzt verteilt Zeronado die Adressen</h4><p style="max-width:72ch">Öffne auf der Seite „Netzwerk“ unter „Netze und VLANs“ dein Heimnetz und schalte dort den DHCP-Server ein. Als Router trägst du die Adresse deines Routers ein.${RT.adresse ? ` <span class="num">${esc(RT.adresse)}</span>` : ''}</p>` : ''}
${a.hinweis ? `<p class="hold">${esc(a.hinweis)}</p>` : ''}${a.quellen.length ? `<p class="m s">${a.quellen.slice(0, 1).map(q => `<a href="${esc(q)}" target="_blank" rel="noreferrer">Hersteller-Seite</a>`).join('')}</p>` : ''}
<h3>Schritt 3: Klappt es?</h3><p style="max-width:72ch">Verbinde deine Geräte danach einmal neu mit dem WLAN. Sonst merken sie es erst nach einigen Stunden.</p>${AS ? '' : `<p class="rtn">${punkt(n ? '' : 'w', n ? `Heute ${n == 1 ? 'hat' : 'haben'} ${n} ${n == 1 ? 'Gerät' : 'Geräte'} hier nachgefragt.` : 'Heute hat noch kein Gerät hier nachgefragt.')}</p><button class="btn" data-m="checkauf">Dieses Gerät prüfen</button>`}
${AS ? '' : auf('rtab', 'Für Fortgeschrittene: Auch Geräte mit eigenem DNS abfangen', `<p style="max-width:72ch;margin-top:8px">Manche Fernseher und Apps fragen einen fest eingebauten DNS-Server und umgehen so den Schutz. Manche Router können diese Anfragen hierher umleiten.</p>${a.abfangen_text || !a.abfangen.length ? `<p style="max-width:72ch;margin-top:8px">${esc(a.abfangen_text || 'Für diesen Router ist kein Weg belegt.')}</p>` : ''}${a.abfangen.length || a.id == 'unifi' ? `${a.id == 'fritzbox' ? '' : '<div class="hold"><b>Bevor du das einschaltest:</b><p>Dieser Server darf nicht selbst umgeleitet werden. Sonst fragt er sich im Kreis und nichts lädt mehr. Kann dein Router ihn nicht ausnehmen, wähle unter „Auflösung“ vorher „Über einen Anbieter“ mit Verschlüsselung.</p><p>Stehen Geräte und Server im selben Netz, braucht der Router zusätzlich eine Regel, die den Absender ersetzt (Masquerade). Umgeleitete Anfragen erscheinen dann unter der Adresse des Routers.</p></div>'}${a.abfangen.length ? rtListe(a.abfangen) : ''}${rtBefehle(a.abfangen_befehle)}<p class="m s">Geht danach nichts mehr, mache die Änderung im Router einfach rückgängig.</p>` : ''}<p class="m s" style="max-width:72ch">Verschlüsseltes DNS lässt sich nicht umleiten. Dagegen hilft die Liste „VPN, Proxy und fremdes DNS“.</p>`)}`}`;
}
// Auf der Seite „Netzwerk“ ist die Hilfe offen, solange noch niemand hier fragt.
const rtTeil = () => {
  const offen = rtOffen ?? !rtGeraete();
  return `<div class="ein rt" id="rt"><div class="quer"><div><h2>Router einrichten</h2><p class="m">Damit alle Geräte geschützt sind, muss dein Router ihnen diesen Server als DNS-Server nennen. Das dauert etwa fünf Minuten.</p></div><button class="btn" data-m="rtum" aria-expanded="${offen}">${offen ? 'Ausblenden' : 'Anleitung zeigen'}</button></div>${offen ? rtSchritte() : ''}</div>`;
};
document.addEventListener('change', e => { if (e.target.id == 'rtw') { if (AS) asLies(); rtWahl = e.target.value; rtZeig(); $('#rtw')?.focus(); } });
Object.assign(MK, {
  rtum: () => { rtOffen = !(rtOffen ?? !rtGeraete()); alles(); $('[data-m=rtum]')?.focus(); },
  rtneu: () => { RT = null; rtFehl = ''; rtZeig(); },
  rtauf: () => { rtOffen = true; geh('netz'); setTimeout(() => $('#rt')?.scrollIntoView({ block: 'start' }), 60); }
});