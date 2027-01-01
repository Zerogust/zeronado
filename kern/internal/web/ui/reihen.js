// Dienste und Listen als ruhige Zeilen, nach Kategorie einklappbar.
// Beim Suchen sind alle Treffer offen, was dabei zugeklappt wird, merkt sich rZu.
const rZu = new Set();
const rAuf = k => such.trim() ? !rZu.has(k) : kOffen.has(k);
const rId = k => 'k-' + k.replace(/[^\p{L}\p{N}]/gu, '');
const rTeil = (key, bild, titel, stand, inhalt) => {
  const o = rAuf(key), id = rId(key);
  return `<section class="rkat" id="${id}"><h2><button class="rkopf" data-m="rkat" data-w="${esc(key)}" aria-expanded="${o}" ${o ? `aria-controls="${id}-i"` : ''}>${bild}<span class="rt">${esc(titel)}</span><span class="rs num">${stand}</span>${RPF}</button></h2>${o ? `<div class="rin" id="${id}-i">${inhalt()}</div>` : ''}</section>`;
};
const RPF = '<svg class="rpf" viewBox="0 0 24 24" aria-hidden="true"><path d="M9 6l6 6-6 6"/></svg>';
const rSw = (an, m, w, t) => `<button class="sw" role="switch" aria-checked="${!!an}" aria-label="${esc(t)}" data-m="${m}" data-w="${esc(w)}"></button>`;

function dienstSeite() {
  const zl = dienstZiele(); if (!zl.some(x => x[0] == dz)) dz = zl[0]?.[0] || 'alle';
  if (!zl.length) return '<div class="titel"><h1>Dienste</h1></div><p class="leer da">Dir ist noch keine Gruppe zugewiesen. Das kann ein Admin unter „Benutzer“ ändern.</p>';
  const n = {}; Object.values(heute.geraete).forEach(g => g.d.forEach(([q, a]) => { if (DN[q]) n[DN[q]] = (n[DN[q]] || 0) + a; }));
  const q = such.trim().toLowerCase(), alle = {}, je = {};
  S0.dienste.forEach(d => { (alle[d.kategorie] ??= []).push(d); if (dienstPasst(d, q)) (je[d.kategorie] ??= []).push(d); });
  (S0.kategorien || []).filter(k => katPasst(k, q)).forEach(k => je[k] ??= []); // manche haben keine einzelnen Dienste, nur Listen
  const ord = Object.keys(KATS), ks = Object.keys(je).sort((a, b) => (ord.indexOf(a) + 1 || 99) - (ord.indexOf(b) + 1 || 99));
  const zeitR = (k, d) => regeln.some(r => r.an && zeitweise(r) && r.tat == 'b' && r.art == 'kat' && r.wer.some(w => kette(dz).includes(w)) && (r.dienst.includes(d) || r.kat.includes(k)));
  const wort = (w, k, d) => w.b ? `<span class="rb">${I('stop')}${w.s == dz ? 'Blockiert' : 'Blockiert für ' + esc(wname(w.s))}</span>` : zeitR(k, d) ? 'Zeitweise blockiert' : d && n[d] ? z(n[d]) + ' heute' : 'Erlaubt';
  // Steht die Auswahl auf „Alle Geräte“, sieht man hier trotzdem, für wen schon etwas gesperrt ist.
  const andere = (k, da) => {
    const r = dz != 'alle' ? [] : regeln.filter(r => r.an && r.tat == 'b' && r.art == 'kat' && (r.kat.includes(k) || r.dienst.some(x => da.some(d => d.name == x)))), w = [...new Set(r.flatMap(x => x.wer))].filter(x => x != 'alle').map(x => x[0] == 'g' ? G[x.slice(2)] || '?' : wname(x));
    return w.length ? `Nur für ${esc(und(w.length > 3 ? [...w.slice(0, 2), w.length - 2 + ' weitere'] : w))} ${r.every(x => !zeitweise(x) && x.kat.includes(k)) ? 'blockiert' : 'teilweise blockiert'}` : '';
  };
  const zeile = (bild, name, unter, w, k, d) => `<div class="rzl">${bild}<span class="rn"><b>${esc(name)}</b>${unter ? `<small>${unter}</small>` : ''}</span><span class="rw num">${wort(w, k, d)}</span>${rSw(w.b, d ? 'di' : 'dk', d || k, name + ' blockieren')}</div>`;
  return `<div class="titel"><h1>Dienste</h1><label class="fuer">Für <select class="feld" id="dziel">${optl(zl, dz)}</select></label><span class="m s">Eingeschaltet heißt blockiert</span></div><div class="dhin">${auf('dgeht', 'Gesperrt, geht aber noch?', '<p class="m s">Eine neue Sperre gilt ab der nächsten Anfrage. Hat ein Gerät die Seite gerade erst benutzt, merkt es sich die Adresse oft noch einige Minuten, dann hilft WLAN kurz aus und wieder an. Geht sie danach immer noch, fragt der Browser vermutlich woanders. <button class="lk" data-m="checkauf">Schutz-Check starten</button></p>')}</div>${ks.map(k => {
    const kw = wirkt(dz, k), da = alle[k] || [], b = da.filter(d => wirkt(dz, k, d.name).b).length, t = da.filter(d => !wirkt(dz, k, d.name).b && zeitR(k, d.name)).length;
    const st = da.length ? `${b ? `<span class="rb">${I('stop')}${b} von ${da.length} blockiert</span>` : t ? '' : andere(k, da) || 'Erlaubt'}${t ? `${b ? ', ' : ''}${t} zeitweise blockiert` : ''}` : kw.b || zeitR(k) ? wort(kw, k) : andere(k, da) || 'Erlaubt';
    return rTeil('dk:' + k, FT(KATS[k] || 'globe', kf(k)), k, st, () => `${zeile('<span></span>', 'Ganze Kategorie', `${k == 'Werbung und Tracking' ? 'Hier sperrst du einzelne Anbieter. Gegen Werbung insgesamt wirken die Listen stärker. ' : ''}${da.length ? 'Auch für alles, was später dazukommt. ' + (S0.katalog.find(x => LKAT[x.id] == k) ? 'Dazu rund ' + z(S0.katalog.find(x => LKAT[x.id] == k).groesse) + ' weitere Seiten. ' : '') : S0.katalog.find(x => LKAT[x.id] == k) ? 'Rund ' + z(S0.katalog.find(x => LKAT[x.id] == k).groesse) + ' Seiten. ' : 'Einzelne Dienste gibt es hier nicht zur Auswahl. '}<button class="lk" data-m="dzeit" data-w="${esc(k)}">Nur zu bestimmten Zeiten</button>`, kw, k)}${je[k].sort((x, y) => (n[y.name] || 0) - (n[x.name] || 0) || rang(x) - rang(y) || x.name.localeCompare(y.name)).map(d => zeile(dienstBild(d), d.name, '', wirkt(dz, k, d.name), k, d.name)).join('')}`);
  }).join('') || `<p class="leer da">${S0.dienste.length ? 'Kein Dienst passt dazu. Lege unter „Regeln“ eine Regel für seine Domain an.' : 'Der Dienste-Katalog wird gerade geladen.'}</p>`}`;
}

// Zwecke, wie sie im Katalog stehen. Was nicht im Katalog ist, sind eigene Listen.
const REIGEN = 'Eigene Listen';
const RZW = { 'Werbung und Tracking': LF.werbung, 'Betrug und Schadsoftware': LF.schad, 'Geräte, die nach Hause telefonieren': LF.telemetrie, 'Inhalte und Jugendschutz': ['schule', kf('Lernen')], 'Umgehung verhindern': LF.umgehung };
const RFT = ['', 'Fehltreffer selten', 'Fehltreffer gelegentlich', 'Fehltreffer öfter'];
// Diese Listen gibt es auch als Kategorie unter „Dienste“.
const LKAT = { nsfw: 'Pornografie', spiel: 'Glücksspiel', dating: 'Dating' };
const ohneWirkung = l => l.fehler && !zeitp(l.geladen);
const rListen = () => [...S0.katalog.map(k => ({ k, l: S0.listen.find(l => l.id == k.id), id: k.id, zw: k.zweck })), ...S0.listen.filter(l => !S0.katalog.some(k => k.id == l.id)).map(l => ({ l, id: l.id, zw: REIGEN }))];
const rZeigListe = id => { const x = rListen().find(y => y.id == id); if (x) kOffen.add('lk:' + x.zw).add('l:' + id); };

function listSeite() {
  const tr = {}, q = such.trim().toLowerCase(), an = S0.listen.filter(l => l.an && !ohneWirkung(l)), alle = rListen();
  Object.values(heute.geraete).forEach(g => Object.entries(g.g).forEach(([k, n]) => tr[k] = (tr[k] || 0) + n));
  const da = alle.filter(({ k, l, zw }) => [l?.name, k?.name, l?.von, k?.von, l?.text, k?.text, zw].flatMap(x => x ? [x, trT(x)] : []).join(' ').toLowerCase().includes(q));
  const zeile = ({ k, l, id, zw }) => {
    const x = { ...k, ...l }, g = l && zeitp(l.geladen), o = kOffen.has('l:' + id), i = rId('l:' + id);
    const gr = l?.domains ? z(l.domains) + ' Domains' : k?.groesse ? 'rund ' + z(k.groesse) + ' Domains' : 'Domainzahl steht nach dem Laden fest';
    const kat = LKAT[id] && !l?.an && wirkt('alle', LKAT[id]).b;
    const st = kat ? `<span class="rb">${I('stop')}Über „Dienste“ blockiert</span>` : !l?.an ? '' : l.fehler ? `<span class="wauf"><i class="p w"></i> ${g ? 'Alte Fassung gilt weiter' : 'Nicht geladen, wirkt nicht'}</span>` : !g ? 'Wird gerade geladen' : z(tr[l.name] || 0) + ' Treffer heute';
    const zl = [['Quelle', x.quelle], ['Ausgabe', x.ausgabe], ['Lizenz', x.lizenz], ...(k?.staerke ? [['Strenge', RFT[k.staerke]]] : []), ...(l ? [['Geladen', g ? wann1(g) : 'noch nicht'], ['Gilt für', gross(und(l.fuer.map(wname))) || 'Niemanden']] : [])].filter(p => p[1]);
    return `<div class="rzl ${wahl === id ? 'on' : ''}">${FI(...(LF[id] || RZW[zw] || lf(id)))}<button class="rn" data-m="lauf" data-w="${esc(id)}" aria-expanded="${o}" ${o ? `aria-controls="${i}"` : ''}><b>${esc(x.name)}${k?.empfohlen ? ' <span class="marke1">Empfohlen</span>' : ''}${RPF}</b><small>${esc([x.von, gr].filter(Boolean).join(', '))}${l?.an && l.fehler ? `<br>${esc(l.fehler.slice(0, 140))}` : ''}</small></button><span class="rw num">${st}</span>${rSw(l?.an, 'lsch', id, x.name)}</div>${o ? `<div class="rmehr" id="${i}"><p>${esc(x.text)}</p>${id == 'umgehung' && darfRegeln() ? `<button class="lk" data-m="katd" data-w="VPN und Privatsphäre">Einzelne Anbieter auswählen</button>` : ''}${kat ? '<p class="m s">Diese Seiten sind schon über „Dienste“ für alle blockiert. Die Liste brauchst du dafür nicht zusätzlich.</p>' : ''}${l?.fehler ? `<p class="hold" style="overflow-wrap:anywhere">${esc(l.fehler)}</p>` : ''}${zl.map(p => `<div class="pr"><span>${p[0]}</span><span>${esc(p[1])}</span></div>`).join('')}${l ? `<button class="lk" data-lw="${esc(id)}">Festlegen, für wen sie gilt</button>` : ''}</div>` : ''}`;
  };
  return `<div class="titel"><h1>Listen</h1><span class="m s num">${an.length} an, zusammen ${z(an.reduce((a, l) => a + l.domains, 0))} Domains</span><button class="btn" data-m="laden" style="margin-left:auto">Jetzt aktualisieren</button></div>${neuBanner()}${[...new Set(da.map(x => x.zw))].map(zw => {
    const a = alle.filter(x => x.zw == zw), n = a.filter(x => x.l?.an && !ohneWirkung(x.l)).length, f = a.filter(x => x.l?.an && x.l.fehler).length;
    return rTeil('lk:' + zw, FT(...(RZW[zw] || lf(''))), zw, `${f ? `<span class="wauf"><i class="p w"></i> ${f} nicht geladen</span>, ` : ''}${n} von ${a.length} an`, () => da.filter(x => x.zw == zw).map(zeile).join(''));
  }).join('') || `<p class="leer da">${q ? 'Keine Liste passt dazu.' : 'Der Katalog wird gerade geladen.'}</p>`}
<p class="m s rfuss">Freiwillige und Projekte pflegen die Listen öffentlich. Dein Server lädt sie direkt dort, einmal am Tag. Klappt das nicht, gilt die letzte Fassung weiter.</p>
<div class="ein">${ez('Eigene Liste', '<span style="display:block;margin-bottom:7px">Adresse einer Hosts-, Domain- oder AdGuard-Liste</span><input class="feld" id="lurl" placeholder="https://" aria-label="Adresse der eigenen Liste" autocomplete="off" spellcheck="false">', '<button class="btn" data-url style="align-self:end">Hinzufügen</button>', 'style="border:0;padding-top:0"')}</div>
<div class="ein" style="padding-top:0"><h2>Für alle freigegeben</h2>${S0.frei.length ? S0.frei.map(f => ez(esc(f.domain), zeitp(f.bis) ? `bis ${uhr(zeitp(f.bis))} Uhr` : '', `<button class="btn" data-weg="${esc(f.domain)}">Zurücknehmen</button>`)).join('') : '<p class="m">Noch nichts. Wenn eine Seite nicht lädt, öffne die blockierte Anfrage im Protokoll und gib sie dort frei.</p>'}</div>
${pfTeil()}`;
}

const RM = {
  rkat: w => { const m = such.trim() ? rZu : kOffen; m.has(w) ? m.delete(w) : m.add(w); alles(); },
  lauf: w => { const k = 'l:' + w; kOffen.has(k) ? kOffen.delete(k) : kOffen.add(k); alles(); },
  lsch: w => {
    const l = S0.listen.find(x => x.id == w), k = S0.katalog.find(x => x.id == w);
    if (l) tu(() => api('PUT', 'listen', { id: w, an: !l.an }), `${l.name} ist ${l.an ? 'aus' : 'an'}`, () => api('PUT', 'listen', { id: w, an: l.an }));
    else tu(() => api('PUT', 'listen', { katalog: w }), `${k.name} ist an und wird jetzt geladen`, () => api('DELETE', 'listen/' + w));
  },
};
// Aus der Suche mit Enter oder Pfeil nach unten zum ersten Treffer
document.addEventListener('keydown', e => {
  if (e.target.id != 'such' || !['Enter', 'ArrowDown'].includes(e.key) || !['dienste', 'listen'].includes(seite)) return;
  const b = $('#haupt .rkopf'); if (b) { e.preventDefault(); b.focus(); }
});
