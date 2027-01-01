// Randansicht einer Kategorie: welche Apps und Websites dahinterstecken.
let apD = null, apK = '', apZ = 0, apL = '';
const apKey = () => [wahl.slice(2), zeit, grp].join('|');
const AP_FRISCH = 9000; // knapp unter dem Takt, in dem sich die Seite auffrischt

function apHole() {
  const key = apKey();
  if (apL == key || apK == key && Date.now() - apZ < AP_FRISCH) return;
  apL = key;
  const p = new URLSearchParams({ tage: zeit, kategorie: wahl.slice(2), ...(grp == 'alle' ? {} : { gruppe: grp }) });
  api('GET', 'apps?' + p).then(d => [d, ''], e => [null, e.message]).then(([d, f]) => {
    if (apL == key) apL = '';
    if (seite != 'start' || !wahl?.startsWith?.('k:') || apKey() != key) return;
    if (d || apK != key) apD = d || { fehler: f || 'Das hat nicht geklappt.' };
    apK = key; apZ = Date.now();
    const s = $('#seite'), t = s.scrollTop, x = fokus();
    rand(); s.scrollTop = t; if (x) $(x)?.focus({ preventScroll: true });
  });
}

// Eine Schätzung auf die Minute genau anzugeben, wäre geschwindelt.
const apDauer = m => 'ca. ' + kDauer(m < 10 ? m : Math.round(m / 5) * 5);
// Nur wenn der ganze Zeitraum gemessen ist, lässt sich „kurz“ wirklich sagen.
const apVon = () => { const v = new Date(); v.setHours(0, 0, 0, 0); v.setDate(v.getDate() + 1 - zeit); return v; };
const apZeit = x => !apD.zeit || x.art == 'technik' || x.anfragen == x.blockiert ? '' : x.minuten ? apDauer(x.minuten) : zeitp(apD.seit) && zeitp(apD.seit) <= apVon() ? 'kurz oder im Hintergrund' : '';
const apZahl = x => gross([apZeit(x), x.anfragen == x.blockiert ? x.anfragen == 1 ? '1 Anfrage, blockiert' : `alle ${z(x.anfragen)} Anfragen blockiert` : zahlw(x.anfragen, 'Anfrage', 'Anfragen') + (x.blockiert ? `, ${z(x.blockiert)} blockiert` : '')].filter(Boolean).join(', '));

// Für wen der Schalter gilt: die gewählte Gruppe, sonst alle Geräte. Eltern
// dürfen nicht für alle schalten, bei ihnen ist es die erste eigene Gruppe.
const apZiel = () => { const l = dienstZiele().map(x => x[0]); return l.includes('g:' + grp) ? 'g:' + grp : l[0]; };

const apTeil = (x, k, ziel) => {
  const key = 'ap:' + (x.domain || x.name), o = kOffen.has(key), id = rId(key), app = x.art == 'app', darf = darfRegeln() && ziel;
  const di = app && S0.dienste.find(d => d.name == x.name), bild = di ? dienstBild(di) : FI(app ? KATS[k] || 'globe' : x.art == 'technik' ? 'server' : 'globe', app ? kf(k) : 'var(--grau)');
  const auf = x.geraete.filter(g => g.minuten).length, ge = auf > 1 ? ` auf ${auf} Geräten` : '';
  const kopf = `<div class="rzl apz">${bild}<button class="rn" data-m="apauf" data-w="${esc(key)}" aria-expanded="${o}" ${o ? `aria-controls="${id}"` : ''}><b>${esc(x.name)}${RPF}</b><small class="num">${ge ? esc(apZahl(x).replace(',', ge + ',')) : apZahl(x)}</small></button>${di && darf ? rSw(wirkt(ziel, di.kategorie, x.name).b, 'apb', ziel + '|' + x.name, `${x.name} für ${wname(ziel)} blockieren`) : ''}</div>`;
  if (!o) return kopf;
  const einzeln = new Set(dienstZiele().map(y => y[0]));
  const geraete = x.geraete.map(g => {
    const w = 'd:' + g.id, d = ger(g.id);
    return `<div class="rzl apz">${FI(d?.sy || 'globe', gfarbe(d))}<span class="rn">${esc(gname(g.id))}<small class="num">${apZahl({ ...g, art: x.art })}</small></span>${di && darf && einzeln.has(w) ? rSw(wirkt(w, di.kategorie, x.name).b, 'apb', w + '|' + x.name, `${x.name} für ${gname(g.id)} blockieren`) : ''}</div>`;
  }).join('');
  const regel = x.art == 'website' && regeln.find(r => r.an && r.art == 'dom' && r.dom == x.domain);
  const tun = x.art == 'website' && (regel ? `<button class="lk" data-re="${esc(regel.id)}">Regel für diese Website ansehen</button>` : darf ? `<button class="lk" data-m="apw" data-w="${esc(x.domain)}">Website blockieren</button>` : '');
  return `${kopf}<div class="apm" id="${id}">${geraete ? `<h4>Geräte</h4>${geraete}` : ''}<h4>${x.zahl > x.domains.length ? `Die ${x.domains.length} häufigsten von ${z(x.zahl)} Domains` : 'Domains'}</h4>${x.domains.map(([d, n, b]) => `<div class="apd"><span>${esc(d)}</span><span class="m num">${b == n ? `${I('stop')}${z(n)}` : z(n)}</span></div>`).join('')}${x.art == 'technik' ? '<p class="m s">Darüber laufen Bilder, Uhrzeit und Zertifikate vieler Anbieter. Welche App dahintersteckt, verrät der Name nicht.</p>' : ''}${tun || ''}</div>`;
};
const apListe = (l, titel, art, k, ziel, mehr) => {
  if (!l.length) return '';
  const a = kOffen.has('apalle:' + art), zeig = a ? l : l.slice(0, 8);
  return `<div class="ab"><h3>${titel}</h3>${zeig.map(x => apTeil(x, k, ziel)).join('')}${l.length > zeig.length ? `<button class="lk" data-m="apauf" data-w="apalle:${art}">Alle ${l.length} anzeigen</button>` : a && mehr ? `<p class="m s">${zahlw(mehr, 'weiterer Eintrag', 'weitere Einträge')} mit weniger Anfragen.</p>` : ''}</div>`;
};
function apInhalt(k) {
  if (apK != apKey()) return '<p class="m" style="margin-bottom:20px">Wird geladen …</p>';
  if (apD.fehler) return `<p class="m" style="margin-bottom:20px">${esc(apD.fehler)}</p>`;
  if (!apD.apps.length) return '<p class="m" style="margin-bottom:20px">In dieser Auswahl gibt es keine Anfragen.</p>';
  const ziel = darfRegeln() ? apZiel() : '', apps = apD.apps.filter(x => x.art == 'app'), rest = apD.apps.filter(x => x.art != 'app'), seit = zeitp(apD.seit), von = apVon();
  const hinweis = !apD.mit_geraet ? 'Dein Protokoll nennt keine Geräte. Deshalb gibt es hier weder Zeiten noch Geräte.'
    : !apD.zeit ? 'Hier fragt vieles von selbst nach. Eine Nutzungszeit lässt sich daraus nicht schätzen.'
      : `Zeiten sind geschätzt: Der Server sieht nur, wann ein Gerät nachfragt.${seit && seit > von ? ` Gemessen wird erst seit ${seit.toDateString() == new Date().toDateString() ? 'heute' : 'dem ' + seit.toLocaleDateString(LOC)}, ${uhr(seit)} Uhr.` : seit ? '' : ' Für diesen Zeitraum gibt es noch keine Messung.'}`;
  return `<p class="m s aph">${hinweis}${apps.length && ziel ? ` Schalter an heißt: für ${esc(wname(ziel))} blockiert.` : ''}</p>${apListe(apps, 'Apps', 'app', k, ziel, 0)}${apListe(rest, 'Websites', 'web', k, ziel, apD.weitere)}`;
}

const katRand = () => {
  const k = wahl.slice(2), r = rechne(), e = r.n - r.b, n = k ? r.kat.find(y => y[0] == k)?.[1] || 0 : e - r.kat.reduce((a, y) => a + y[1], 0);
  const ge = k ? r.ge.map(g => [g.d.name, g.kat[k] || 0]).filter(g => g[1]).sort((a, b) => b[1] - a[1]) : [];
  apHole();
  return `<div class="kd">${FT(KATS[k] || 'globe', kf(k))}<div><h2>${esc(k || 'Ohne Kategorie')}</h2><span class="m num">${zahlw(n, 'erlaubte Anfrage', 'erlaubte Anfragen')} ${zeit == 1 ? 'heute' : 'in ' + zeit + ' Tagen'}</span></div>${zu}</div>${apInhalt(k)}${ge.length > 1 ? `<div class="ab"><h3>Geräte</h3>${ge.map(y => `<div class="top"><span class="cut">${esc(y[0])}</span><span class="m num s">${z(y[1])}</span><span class="bar"><i style="width:${y[1] / ge[0][1] * 100}%;background:${kf(k)}"></i></span></div>`).join('')}</div>` : ''}${k ? `<div class="ab"><h3>Regeln</h3>${regelKlein(regeln.filter(y => y.kat.includes(k)), 'Noch keine Regel für diese Kategorie.')}</div>${darfRegeln() ? `<button class="btn" data-m="katd" data-w="${esc(k)}" style="width:100%;margin-bottom:9px">Alle Dienste dieser Kategorie</button><button class="btn" data-nk="${esc(k)}" style="width:100%">Regel für ${esc(k)} erstellen</button>` : ''}` : ''}`;
};
// Zugang zu allem, was in keine Kategorie passt
const apOhne = (r, e) => { const n = e - r.kat.reduce((a, y) => a + y[1], 0); return n > 0 ? `<button class="lk" data-m="apohne">${zahlw(n, 'Anfrage', 'Anfragen')} ohne Kategorie ansehen</button>` : ''; };

Object.assign(MK, {
  apauf: w => { kOffen.has(w) ? kOffen.delete(w) : kOffen.add(w); alles(); },
  apohne: () => waehle('k:'),
  apw: w => { const x = apZiel(); neueRegel({ art: 'dom', dom: w, wer: x ? [x] : [] }); },
  apb: w => {
    const i = w.lastIndexOf('|'), ziel = w.slice(0, i), name = w.slice(i + 1), k = S0.dienste.find(d => d.name == name).kategorie, b = !wirkt(ziel, k, name).b;
    tu(() => schalteDienst(ziel, k, name, b), `${name} ist für ${wname(ziel)} ${b ? 'blockiert' : 'erlaubt'}`, () => schalteDienst(ziel, k, name, !b));
  },
});
