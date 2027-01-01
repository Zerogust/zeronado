// Unten in der Navigation: läuft alles, und wie ausgelastet ist der Server?
// Hier steht nur der Betrieb. Was sonst zu tun ist, steht unter „Steht an“.

let ohneNetz = false; // der letzte Abruf ist gescheitert, die Zahlen sind alt

// Das Dringendste zuerst: [Punkt, Überschrift, Erklärung, Seite]
function betriebStand() {
  if (ohneNetz) return ['b', 'Keine Verbindung', 'Der Server antwortet gerade nicht.', 'server'];
  if (!admin()) return S0.gestoert ? ['w', 'Reserve springt ein', '', ''] : ['', 'Alles läuft', '', ''];
  const s = S0.server, v = S0.verbund, kaputt = S0.listen.filter(l => l.an && l.fehler).length;
  const still = v.neben.find(n => zeitp(n.zuletzt) && Date.now() - zeitp(n.zuletzt) > 12e4);
  if (S0.gestoert) return ['w', 'Reserve springt ein', 'Das eigene Auflösen ist gestört.', 'aufl'];
  if (v.folgt?.fehler) return ['w', 'Hauptserver fehlt', 'Der letzte Stand gilt weiter.', 'server'];
  if (still) return ['w', 'Zweiter Server fehlt', `${still.meldung.name || 'Er'} meldet sich nicht.`, 'server'];
  const ab = v.neben.find(n => n.meldung?.abgelehnt);
  if (ab) return ['w', 'Abgleich klappt nicht', `${ab.meldung.name} übernimmt die Einstellungen nicht.`, 'server'];
  if (s.platz && s.platz_frei / s.platz < .05) return ['w', 'Speicherplatz wird knapp', '', 'server'];
  if (s.cpu > 85) return ['w', 'Stark ausgelastet', '', 'server'];
  if (kaputt) return ['w', kaputt == 1 ? 'Eine Liste lädt nicht' : kaputt + ' Listen laden nicht', 'Die übrigen Listen schützen weiter.', 'listen'];
  return ['', 'Alles läuft', '', 'server'];
}
function betriebFeld() {
  const v = S0.verbund || { neben: [] }, abgl = v.folgt ? v.folgt.gleich : v.neben.find(n => zeitp(n.zuletzt))?.gleich;
  const [p, titel, text, ziel] = betriebStand(), kopf = `<span class="bk"><i class="p ${p}"></i><b>${esc(titel)}</b></span>${text ? `<small>${esc(text)}</small>` : ''}`;
  if (!admin()) return `<div class="srv bfeld">${kopf}</div>`;
  const s = S0.server, gb = n => (n / 2 ** 30).toLocaleString(LOC, { maximumFractionDigits: 1 }), voll = s.platz ? Math.round(100 - s.platz_frei / s.platz * 100) : 0;
  const balken = (name, n, grenze, t) => `<span class="bz2" title="${esc(t)}"><span>${name}</span><span class="bar"><i class="${n > grenze ? 'w' : ''}" style="width:${Math.max(2, Math.min(100, n))}%"></i></span><span class="num">${n} %</span></span>`;
  const zeile = (name, t) => `<span class="bz2"><span>${name}</span><span class="num bw">${esc(t)}</span></span>`, zahl = 1 + !!v.folgt + v.neben.filter(n => zeitp(n.zuletzt)).length;
  const werte = (s.cpu >= 0 ? balken('Prozessor', Math.round(s.cpu), 85, 'So viel Rechenleistung braucht Zeronado gerade') : '')
    + (s.platz ? balken('Speicherplatz', voll, 95, `${gb(s.platz_frei)} von ${gb(s.platz)} GB frei`) : '')
    + zeile('Arbeitsspeicher', z(s.speicher_mb) + ' MB') + (zahl > 1 && !p ? zeile('Zwei Server', abgl === undefined ? 'verbunden' : abgl ? 'gleicher Stand' : 'gleicht ab') : '');
  return `<button class="srv bfeld" data-s="${ziel}">${kopf}<span class="bwerte ${ohneNetz ? 'alt' : ''}">${werte}</span></button>`;
}
