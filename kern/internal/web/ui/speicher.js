// Zwischenspeicher auf der Seite „Auflösung“: Zahlen, Größe, Haltbarkeit, Leeren.
// Ergänzt mehr.js.

let SP = null;
async function ladeSp() { try { SP = await api('GET', 'zwischenspeicher'); if (seite == 'aufl' && !form) alles(); } catch (e) { if (e.message) schlecht(e.message); } }
const dauerT = s => s < 60 ? s + ' Sekunden' : s < 3600 ? zahlw(Math.round(s / 60), 'Minute', 'Minuten') : s < 86400 ? zahlw(Math.round(s / 3600), 'Stunde', 'Stunden') : zahlw(Math.round(s / 86400), 'Tag', 'Tage');

const spTeil = () => {
  const d = E0().dns, n = SP ? SP.treffer + SP.fehlt : 0, dl = l => l.map(s => [s, dauerT(s)]);
  return `<div class="ein" style="padding-top:0"><h2>Zwischenspeicher</h2><p class="m">Was schon einmal gefragt wurde, kommt sofort von hier.</p>
<div class="spz">${[[SP ? z(SP.eintraege) : '–', 'Antworten gemerkt'], [n ? Math.round(SP.treffer / n * 100) + ' %' : '–', 'ohne Nachfrage beantwortet'], [SP ? z(SP.vorab + SP.sofort) : '–', 'im Hintergrund erneuert']].map(x => `<div><b class="num">${x[0]}</b><span class="m s">${x[1]}</span></div>`).join('')}</div>
<p class="m s">${SP ? `Gezählt seit ${wann1(new Date(SP.seit * 1000))}.${SP.verdraengt ? ` ${z(SP.verdraengt)} Antworten wurden aus Platzmangel entfernt.` : ''}` : 'Wird geladen …'}</p>
${auswahl('dns.zwischenspeicher', 'Größe', 'So viele Antworten passen hinein. Mehr brauchen mehr Arbeitsspeicher, für einen Haushalt reicht „Mittel“.', mitListe([[16000, 'Klein, 16.000'], [64000, 'Mittel, 64.000'], [256000, 'Groß, 256.000'], [1000000, 'Sehr groß, 1 Million']], d.zwischenspeicher, z))}
${auf('sperw', 'Erweitert', `${auswahl('dns.merken_min', 'Mindestens merken', 'Spart Nachfragen bei Domains mit sehr kurzer Vorgabe. Ist eine Seite gerade umgezogen, dauert es so lange, bis sie wieder geht.', mitListe([[0, 'Wie vorgegeben'], ...dl([60, 300, 900, 3600])], d.merken_min, dauerT))}
${auswahl('dns.merken_max', 'Höchstens merken', 'Änderungen kommen schneller an, dafür wird öfter nachgefragt.', mitListe([[0, 'Wie vorgegeben'], ...dl([300, 3600, 21600, 86400])], d.merken_max, dauerT))}
${schalter('dns.sofort_antworten', 'Sofort antworten', 'Ist eine gemerkte Antwort abgelaufen, bekommt das Gerät sie bis zu eine Stunde lang trotzdem gleich, und sie wird im Hintergrund erneuert. Ist eine Seite gerade umgezogen, klappt der erste Aufruf vielleicht nicht, der nächste schon.')}
${schalter('dns.alte_antworten', 'Bei Störung alte Antworten nutzen', 'Schon besuchte Seiten werden weiter gefunden, wenn ein DNS-Server ausfällt.')}`).replace('<details', '<details class="hinten"')}
${ez('Eine Domain vergessen', 'Hilft, wenn eine Seite umgezogen ist und hier noch die alte Adresse steht.', '<span class="zeile"><input class="feld kurz" id="spd" placeholder="beispiel.de" aria-label="Domain" autocomplete="off" spellcheck="false"><button class="btn" data-m="spweg">Vergessen</button></span>')}
${ez('Alles vergessen', `Der erste Aufruf jeder Seite dauert danach einen Moment länger.${S0.verbund.folgt || S0.verbund.neben.length ? ' Gilt nur für diesen Server.' : ''}`, '<button class="btn rot" data-m="spleer" data-sicher="Wirklich leeren?">Leeren</button>')}</div>`;
};

Object.assign(MK, {
  spleer: () => tu(async () => { SP = await api('DELETE', 'zwischenspeicher'); }, 'Zwischenspeicher geleert'),
  spweg() { const d = $('#spd').value.trim(); if (d) tu(async () => { SP = await api('DELETE', 'zwischenspeicher?domain=' + enc(d)); }, `Gemerktes zu ${d} vergessen`); }
});
