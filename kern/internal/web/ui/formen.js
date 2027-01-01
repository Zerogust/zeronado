'use strict';
// Darstellung der Anteile auf der Übersicht: Leiste, Balken oder Kreis.
// Gilt wie das Aussehen nur für dieses Gerät.
const FORMEN = { leiste: 'Leiste', balken: 'Balken', kreis: 'Kreis' };
const FORMB = { leiste: 'M3 9h18v6H3zM9 9v6M15 9v6', balken: 'M4 6h15M4 12h10M4 18h6', kreis: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 8.500a3.500 3.500 0 1 0 0 7 3.500 3.500 0 0 0 0-7zM12 3v5.500M15 14l4.200 3.600' };
const FFELD = { antwort: 'Antworten', womit: FELD.womit, geraete: FELD.geraete, blockiert: FELD.blockiert, gefragt: FELD.gefragt, grund: FELD.grund, typen: FELD.typen, gruppen: FELD.gruppen };
let formen = merk.lies('formen', {});
const formVon = k => FORMEN[formen[k]] ? formen[k] : k == 'antwort' ? 'leiste' : 'balken';
const formWahl = k => `<div class="fwahl" role="group" aria-label="Darstellung von ${FFELD[k]}">${Object.entries(FORMEN).map(([f, t]) => `<button data-m="form" data-w="${k}|${f}" aria-pressed="${formVon(k) == f}"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="${FORMB[f]}"/></svg>${t}</button>`).join('')}</div>`;
const formTafel = () => `<div class="ftaf"><div class="ftk"><h2>Übersicht anpassen</h2><button class="btn h" data-an>Fertig</button></div><p class="m">Gilt auf diesem Gerät.</p><div class="ftr"><span></span><span class="m s">Alle auf einmal</span><div class="fwahl" role="group" aria-label="Darstellung von allem">${Object.entries(FORMEN).map(([f, t]) => `<button data-m="form" data-w="*|${f}" aria-pressed="${Object.keys(FFELD).every(k => formVon(k) == f)}"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="${FORMB[f]}"/></svg>${t}</button>`).join('')}</div></div>
${[['antwort', FFELD.antwort], ...Object.entries(FELD)].map(([k, n]) => `<div class="ftr">${k == 'antwort' ? '<span></span>' : `<button class="sw" role="switch" data-fe="${k}" aria-checked="${felder.has(k)}" aria-label="${n} anzeigen"></button>`}<span>${n}</span>${FFELD[k] ? formWahl(k) : ''}</div>`).join('')}</div>`;

// Teile: [Name, Wert, Farbe]. Was fehlt, erscheint als „Übrige“.
const formTeile = (l, summe) => { const t = l.filter(x => x[1] > 0), rest = summe - t.reduce((a, x) => a + x[1], 0); return rest > 0 ? [...t, ['Übrige', rest, 'var(--grau)']] : t; };
const formTitel = (x, s) => `${x[0]}: ${z(x[1])}, ${pz(x[1], s)}`;
const kreis = (t, mitte = '') => {
  const s = t.reduce((a, x) => a + x[1], 0); if (!s) return '';
  let ab = 0; const luecke = t.length > 1 ? .9 : 0;
  return `<div class="krs"><svg viewBox="0 0 42 42" role="img" aria-label="${esc(t.map(x => formTitel(x, s)).join('; '))}">${t.map(x => { const p = x[1] / s * 100, l = Math.max(.35, p - luecke), c = `<circle cx="21" cy="21" r="15.9155" pathLength="100" style="stroke:${x[2]}" stroke-dasharray="${l.toFixed(3)} ${(100 - l).toFixed(3)}" stroke-dashoffset="${(-ab).toFixed(3)}" ${x[3] ? 'class="matt"' : ''}><title>${esc(formTitel(x, s))}</title></circle>`; ab += p; return c; }).join('')}</svg>${mitte ? `<div class="krm">${mitte}</div>` : ''}</div>`;
};
const strich = t => { const s = t.reduce((a, x) => a + x[1], 0); return `<div class="strf" role="img" aria-label="${esc(t.map(x => formTitel(x, s)).join('; '))}">${t.map(x => `<i style="--f:${x[2]};flex:${x[1]}" title="${esc(formTitel(x, s))}"></i>`).join('')}</div>`; };
// Eigene Farben gelten, wenn sie sich unterscheiden, sonst feste Farben der Reihe nach.
const formFarben = l => new Set(l.map(x => x[2])).size == l.length && l.every(x => x[2]) ? l.map(x => x[2]) : l.map((_, i) => `var(--k${i % 8 + 1})`);
const formMit = (form, l, summe, liste) => { const t = formTeile(l, summe); return !t.length ? liste : form == 'kreis' ? `<div class="mkr">${kreis(t)}<div>${liste}</div></div>` : strich(t) + liste; };

// Antworten in der großen Fläche oben
const formAntwort = r => {
  const f = formVon('antwort'), p1 = w => (w / r.n * 100).toLocaleString(LOC, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + ' %', knopf = a => `data-k="${a[0]}" aria-pressed="${hellK == a[0]}"`;
  if (f == 'balken') return `<div class="hbal">${ART.map(a => `<button ${knopf(a)} class="${hellK == a[0] ? 'on' : ''}"><span>${a[1]}</span><b class="num">${p1(r[a[0]])}</b><span class="m s num">${z(r[a[0]])}</span><span class="bar"><i style="width:${r[a[0]] / r.n * 100}%;background:${a[2]}"></i></span></button>`).join('')}</div>`;
  const bl = `<div class="bl">${ART.map(a => `<button ${knopf(a)} class="${hellK == a[0] ? 'on' : ''}" style="--f:${a[2]}"><b class="num">${p1(r[a[0]])}</b><span class="s"><i class="q" style="background:${a[2]}"></i>${a[1]}</span><br><span class="m s num">${z(r[a[0]])}</span></button>`).join('')}</div>`;
  if (f == 'kreis') return `<div class="hkr">${kreis(ART.filter(a => r[a[0]]).map(a => [a[1], r[a[0]], a[2], hellK && hellK != a[0]]), `<b class="num">${pz(r.b, r.n)}</b><span class="m s">blockiert</span>`)}${bl}</div>`;
  return `<div class="band">${ART.filter(a => r[a[0]]).map(a => `<button data-k="${a[0]}" class="${hellK && hellK != a[0] ? 'matt' : ''}" style="--f:${a[2]};flex:${r[a[0]]}" title="${a[1]}: ${pz(r[a[0]], r.n)}" aria-label="${a[1]}: ${pz(r[a[0]], r.n)}"></button>`).join('')}</div>${bl}`;
};
const FM = { form: w => { const [k, f] = w.split('|'); (k == '*' ? Object.keys(FFELD) : [k]).forEach(x => formen[x] = f); merk.setze('formen', formen); alles(); $(`[data-m=form][data-w="${w}"]`)?.focus({ preventScroll: true }); } };