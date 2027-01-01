'use strict';
// Öffentliche Anfrageseite ohne Anmeldung. Der Server erkennt das Gerät an
// seiner Adresse. Unter einer umgeleiteten Domain steht diese in location.hostname.
// Formular und Listen sind getrennt, damit das Auffrischen keine Eingaben löscht.
// Alles aus dem Netz läuft durch esc().

const $ = s => document.querySelector(s);
const esc = t => String(t ?? '').replace(/[&<>"']/g, c => '&#' + c.charCodeAt(0) + ';');
const uhr = t => new Date(t).toLocaleTimeString(LOC, { hour: '2-digit', minute: '2-digit' });
const gueltig = t => { const d = new Date(t || 0); return d.getFullYear() > 2000 ? d : null; };
const dauer = m => { m = Math.round(m); const h = Math.floor(m / 60), r = m % 60; return h ? h + ' Std.' + (r ? ' ' + r + ' Min.' : '') : r + ' Min.'; };
const wann = t => { const d = new Date(t); return (d.toDateString() == new Date().toDateString() ? '' : d.toLocaleDateString(LOC, { day: 'numeric', month: 'numeric' }) + ' ') + uhr(d) + ' Uhr'; };
const CODES = { G1: 'Das Internet ist für dieses Gerät gesperrt', G2: 'Gerade ist Internet-Pause', Z1: 'Die Zeit ist aufgebraucht', Z2: 'Gerade ist nicht die erlaubte Uhrzeit', Z3: 'Das Kontingent der Woche oder des Monats ist aufgebraucht', K1: 'Nur erlaubte Seiten sind offen', K2: 'Es ist Hausaufgabenzeit', R1: 'Eine eigene Regel sperrt die Seite', L1: 'Die Seite steht auf einer Blockliste', L2: 'Die Seite leitet zu einer Adresse weiter, die auf einer Blockliste steht', B1: 'Der Betrugsschutz sperrt die Seite', H1: 'Der Heimnetz-Schutz sperrt die Seite' };
// Hier steht zuerst, warum gesperrt ist. Anfragen bleibt möglich, aber leiser.
const RAT = {
  B1: 'Die Seite könnte gefälscht sein, um an Passwörter oder Geld zu kommen. Gib dort nichts ein. Bitte nur um Freigabe, wenn du die Adresse sicher kennst.',
  H1: 'Die Seite kommt aus dem Internet, zeigt aber auf ein Gerät bei dir zu Hause. So kann jemand versuchen, an Router oder Kameras zu kommen. Meist musst du nichts tun.'
};
// Bei diesen Codes hilft es nicht, eine einzelne Seite freizugeben.
const OHNE = ['G1', 'G2', 'Z1', 'Z2', 'Z3'], hier = location.hostname;
// Eine IP-Adresse oder ein Name ohne Punkt ist nie eine umgeleitete Seite.
const umgeleitet = /\./.test(hier) && !/^[\d.]+$/.test(hier);

let H = null, konto = '', war = '', lauf = 0, tm;

async function hole(m, p, b) {
  let r, j = null;
  try { r = await fetch('/api/' + p, { method: m, headers: b ? { 'Content-Type': 'application/json' } : {}, body: b ? JSON.stringify(b) : undefined }); } catch { throw new Error('Der Server ist gerade nicht erreichbar. Die Seite versucht es von selbst weiter.'); }
  try { j = await r.json(); } catch { /* keine Antwort im erwarteten Format */ }
  if (!r.ok || !j) throw new Error(j?.fehler || 'Der Server hat einen Fehler gemeldet.');
  return j;
}
function melde(t) { $('#meldung').textContent = t; clearTimeout(tm); tm = setTimeout(() => $('#meldung').textContent = '', 6000); }

// Nur zeichnen, was sich geändert hat, und den Fokus behalten.
function setze(id, h) {
  const e = $(id); e.hidden = !h; if (e.dataset.stand === h) return;
  const a = document.activeElement, f = a && e.contains(a) && ['domain', 'konto'].find(k => a.dataset[k]);
  const wert = f && a.dataset[f]; e.innerHTML = h; e.dataset.stand = h;
  if (f) [...e.querySelectorAll('button')].find(b => b.dataset[f] == wert)?.focus({ preventScroll: true });
}
// Der Server schreibt "Liste: …", "Regel: …" oder "Zeit: Konto, …".
const grundText = (x, konto) => {
  const g = x.grund || CODES[x.code] || 'Der Grund ist nicht bekannt', l = g.match(/^Liste: (.*?)(?:, über die Weiterleitung zu (.*))?$/);
  const t = l ? 'Steht auf der Liste „' + l[1] + '“' + (l[2] ? ', erreicht über ' + l[2] : '') : g.replace(/^Regel: /, 'Eigene Regel: ').replace(konto ? 'Zeit: ' + konto + ', ' : 'Zeit: ', '');
  return (t.charAt(0).toUpperCase() + t.slice(1)).replace(/[.!?]?$/, '.');
};
const gefragt = d => (H.offen || []).some(o => o.art != 'zeit' && o.domain == d);
const zeitGefragt = k => (H.offen || []).some(o => o.art == 'zeit' && o.konto == k);
const knopf = (x, haupt) => !H.geraet.bekannt || OHNE.includes(x.code) ? '' : gefragt(x.domain) ? '<button disabled>Schon angefragt</button>' : `<button ${haupt ? 'class="haupt"' : ''} data-domain="${esc(x.domain)}">Freigabe anfragen</button>`;

function zeichne() {
  const g = H.geraet, d = H.domain?.blockiert ? H.domain : null, zeiten = H.zeiten || [], lern = gueltig(H.lernen_bis), ruhe = gueltig(H.ruhe_bis), jetzt = gueltig(H.jetzt) || new Date();
  const name = g.bekannt ? g.name : 'Dieses Gerät ist noch nicht eingerichtet';
  setze('#kopf', `<h1>${esc(name)}</h1><p class="m">${!g.bekannt ? 'Es fehlt nur noch ein Name. Dann kannst du hier um Freigaben und mehr Zeit bitten.' : H.gesperrt ? 'Das Internet ist für dieses Gerät gerade gesperrt. (G1)' : ruhe && ruhe > jetzt ? `Internet-Pause bis ${uhr(ruhe)} Uhr. Danach geht es von selbst weiter. (G2)` : lern && lern > jetzt ? H.lernen_sperrt ? `Hausaufgabenzeit bis ${uhr(lern)} Uhr.${H.lernen_sperrt.length ? ` Bis dahin gesperrt: ${esc(H.lernen_sperrt.join(', '))}.` : ''}` : `Hausaufgabenzeit bis ${uhr(lern)} Uhr. Bis dahin sind nur Lernseiten und erlaubte Seiten offen.` : 'Hier siehst du deine Zeit und kannst um Freigabe bitten.'}</p>`);
  eigenN = new Set([g.name, ...zeiten.map(t => t.name)].filter(Boolean));
  document.title = trT(d ? d.domain + ' ist gesperrt' : 'Meine Zeit und Freigaben');
  if (d) war = d.domain;
  setze('#gesperrt', d ? `<div class="kopf"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM6 6l12 12"/></svg><div><h2>${esc(d.domain)} ist gesperrt</h2><p>${esc(grundText(d))}</p><p class="m s code">Fehlercode <b>${esc(d.code)}</b></p></div></div>${RAT[d.code] ? `<p class="hinweis">${RAT[d.code]}</p>` : ''}${knopf(d, !RAT[d.code])}${g.bekannt && ['Z1', 'Z2', 'Z3'].includes(d.code) ? '<p style="margin-top:12px">Unten kannst du um mehr Zeit bitten.</p>' : ''}`
    : war ? `<h2>${esc(war)} ist jetzt frei</h2><p class="m">Lädt die Seite noch nicht, warte eine Minute und versuche es noch einmal.</p><button class="haupt" data-neu>Seite öffnen</button>` : '');
  setze('#unbekannt', g.bekannt ? '' : `<p class="m s">Adresse dieses Geräts</p><div class="adr"><b id="adresse">${esc(g.ip)}</b><button data-adr>Kopieren</button></div><p>Schick diese Adresse der Person, die sich bei euch um Zeronado kümmert. Sie öffnet dort „Geräte“ und gibt dem Gerät einen Namen.</p><p class="m s">Diese Seite merkt von selbst, wenn es so weit ist.</p>`);
  setze('#zeiten', zeiten.length ? '<h2>Deine Zeit heute</h2>' + zeiten.map(t => {
    const ohne = t.erlaubt < 0, leer = !ohne && t.rest <= 0, alle = t.fenster?.length ? t.fenster : t.von || t.bis ? [t] : [];
    const fenster = alle.length ? 'Erlaubt ' + alle.map(f => f.von && f.bis ? `von ${esc(f.von)} bis ${esc(f.bis)}` : f.von ? `ab ${esc(f.von)}` : `bis ${esc(f.bis)}`).join(', ').replace(/, ([^,]*)$/, ' und $1') + ' Uhr' : '';
    // Begrenzt heute das Kontingent und nicht der Tag, wäre „von 9 Std.“ irreführend.
    const knapp = t.gesamt_rest >= 0 && !ohne && t.rest >= t.gesamt_rest, summe = [t.gesamt_rest >= 0 ? `${t.zeitraum == 'monat' ? 'Diesen Monat' : 'Diese Woche'} noch ${dauer(t.gesamt_rest)}` : '', t.angespart > 0 && t.gesamt_rest != 0 ? dauer(t.angespart) + ' angespart' : ''].filter(Boolean).join(', ');
    return `<div class="zeit"><div class="oben"><b>${esc(t.name)}</b><span class="rest ${leer || t.code ? 'zu' : ''}">${t.code == 'Z2' ? 'Gerade zu' : ohne ? 'Ohne Grenze' : t.erlaubt == 0 && t.code != 'Z3' ? 'Heute gesperrt' : leer ? 'Aufgebraucht' : 'Noch ' + dauer(t.rest)}</span></div>${ohne ? '' : `<div class="balken" aria-hidden="true"><i class="${leer ? 'zu' : t.rest <= 15 ? 'bald' : ''}" style="width:${t.erlaubt ? Math.min(100, t.genutzt / t.erlaubt * 100) : 100}%"></i></div>`}<p class="m s">${[ohne ? '' : knapp ? `Heute ${dauer(t.genutzt)} genutzt` : !t.erlaubt ? '' : `${dauer(t.genutzt)} von ${dauer(t.erlaubt)} genutzt`, t.code == 'Z2' ? '' : fenster].filter(Boolean).join('. ')}</p>${summe ? `<p class="m s">${summe}</p>` : ''}${t.code ? `<p class="s">${t.code == 'Z2' && fenster ? `${fenster}. ${alle.length > 1 ? esc(grundText(t, t.name)) : ''}` : esc(grundText(t, t.name))} <span class="m">(${esc(t.code)})</span></p>` : ''}</div>`;
  }).join('') : '');

  const waehlbar = g.bekannt ? zeiten.filter(t => t.erlaubt >= 0 || t.code == 'Z2') : []; if (!waehlbar.some(t => t.id == konto)) konto = (waehlbar.find(t => t.code && !zeitGefragt(t.id)) || waehlbar.find(t => !zeitGefragt(t.id)) || waehlbar[0])?.id || '';
  $('#mehr').hidden = !waehlbar.length;
  setze('#konten', waehlbar.length > 1 ? waehlbar.map(t => `<button data-konto="${esc(t.id)}" aria-pressed="${t.id == konto}">${esc(t.name)}</button>`).join('') : '');
  knoepfe();

  setze('#offen', H.offen?.length ? '<h2>Wartet auf Antwort</h2>' + H.offen.map(o => `<div class="zeile"><div><b>${o.art == 'zeit' ? dauer(o.minuten) + ' mehr bei ' + esc(zeiten.find(t => t.id == o.konto)?.name || 'einem Zeitkonto') : esc(o.domain)}</b><p class="m">Angefragt ${wann(o.zeit)}</p></div></div>`).join('') : '');
  const l = (H.zuletzt || []).filter(x => x.domain != d?.domain);
  setze('#zuletzt', l.length ? '<h2>Zuletzt gesperrt</h2>' + l.map(x => `<div class="zeile${RAT[x.code] ? ' rat' : ''}"><div><b>${esc(x.domain)}</b><p class="m">${esc(grundText(x))} ${wann(x.zeit)}, Code ${esc(x.code)}</p>${RAT[x.code] ? `<p>${RAT[x.code]}</p>` : ''}</div>${knopf(x)}</div>`).join('') : '');

  const x = d || H.zuletzt?.[0], t = [['Gerät', g.bekannt ? g.name : 'noch ohne Namen'], ['IP-Adresse', g.ip], ['Zeit', jetzt.toLocaleString(LOC)], ...(x ? [['Domain', x.domain], ['Fehlercode', x.code + ', ' + (CODES[x.code] || x.grund)]] : H.gesperrt ? [['Fehlercode', 'G1, ' + CODES.G1]] : [])].map(p => p.join(': ')).join('\n');
  $('#suche').hidden = !g.bekannt && !x && !H.gesperrt; if (!markiert()) $('#angaben').textContent = t;
}
// Wer den Text gerade markiert hat, soll ihn in Ruhe kopieren können.
const markiert = () => { const s = getSelection(); return s && !s.isCollapsed && $('#angaben').contains(s.anchorNode); };
function knoepfe() {
  document.querySelectorAll('[data-konto]').forEach(b => b.setAttribute('aria-pressed', b.dataset.konto == konto));
  const da = zeitGefragt(konto), s = $('#senden'); s.disabled = da; s.textContent = da ? 'Schon angefragt' : 'Anfragen';
}
async function lade() {
  const nr = ++lauf;
  try {
    const h = await hole('GET', 'hier' + (umgeleitet ? '?domain=' + encodeURIComponent(hier) : '')); if (nr != lauf) return;
    H = h; $('#stoerung').hidden = true; zeichne();
  } catch (e) {
    if (nr != lauf) return; const s = $('#stoerung'); if (s.textContent != e.message) s.textContent = e.message; s.hidden = false;
    if (!H) $('#kopf').innerHTML = '<h1>Das hat nicht geklappt</h1>';
  }
}
async function frage(b, daten, text) {
  b.disabled = true;
  try { await hole('POST', 'hier/anfrage', daten); melde(text); if (daten.konto) $('#text').value = ''; await lade(); } catch (e) { melde(e.message); b.disabled = false; }
}
async function kopiere(p, b) {
  let ok = false;
  try { await navigator.clipboard.writeText(p.textContent); ok = true; } catch { // ohne HTTPS gibt es die Zwischenablage nicht
    const a = document.createElement('textarea'); a.value = p.textContent; a.style.cssText = 'position:fixed;opacity:0'; document.body.append(a); a.select();
    try { ok = document.execCommand('copy'); } catch { /* unten steht, was dann hilft */ } a.remove(); b.focus({ preventScroll: true });
  }
  if (!ok) getSelection().selectAllChildren(p);
  melde(ok ? 'Kopiert' : 'Kopieren ging nicht. Der Text ist markiert, kopiere ihn von Hand.');
}

document.addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b) return; const d = b.dataset;
  if (d.domain) frage(b, { domain: d.domain }, 'Freigabe angefragt');
  else if (d.konto) { konto = d.konto; knoepfe(); }
  else if (d.min) document.querySelectorAll('[data-min]').forEach(x => x.setAttribute('aria-pressed', x == b));
  else if (b.id == 'senden') frage(b, { konto, minuten: +$('[data-min][aria-pressed=true]').dataset.min, text: $('#text').value.trim() }, 'Mehr Zeit angefragt');
  else if (b.id == 'kopieren') kopiere($('#angaben'), b);
  else if ('adr' in d) kopiere($('#adresse'), b);
  else if ('neu' in d) location.reload();
});
setInterval(() => { if (!document.hidden) lade(); }, 20000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) lade(); });
sprBereit.then(lade);
