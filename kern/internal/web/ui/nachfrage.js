// Fehlersuche im Protokoll: eine Domain direkt bei einem eingerichteten
// DNS-Server abfragen, an Listen, Regeln und Zwischenspeicher vorbei.

const NFTYP = ['A', 'AAAA', 'CNAME', 'HTTPS', 'MX', 'NS', 'TXT'];
let NF = { domain: '', ziel: 'alle', typ: '', lauf: false, l: null, roh: new Set() };
const nfZiele = () => [{ name: 'Eigenes Auflösen', adresse: '', protokoll: '' }, ...S0.aufloesung.anbieter.map(x => ({ name: x.name, adresse: x.adresse, protokoll: x.protokoll || '', aus: !x.an }))];
const nfUrteil = x => {
  if (!x.ok) return ['b', x.text || 'Keine Antwort'];
  const l = x.antworten.filter(a => a.typ == x.typ), nix = l.length && l.every(a => ['0.0.0.0', '::', '127.0.0.1'].includes(a.wert));
  return { NXDOMAIN: ['w', 'Diese Domain gibt es nicht'], SERVFAIL: ['b', 'Kann die Domain gerade nicht auflösen'], REFUSED: ['b', 'Lehnt die Anfrage ab'] }[x.ergebnis]
    || (x.ergebnis != 'NOERROR' ? ['b', 'Meldet ' + x.ergebnis] : nix ? ['w', 'Blockiert die Domain selbst'] : l.length ? ['', 'Antwortet normal'] : ['w', 'Domain bekannt, aber kein Eintrag vom Typ ' + x.typ]);
};
const nfZeile = (x, i) => {
  const [p, t] = nfUrteil(x), auf = NF.roh.has(i);
  return `<div class="nfz"><div class="nfk"><i class="p ${p}"></i><b class="cut">${esc(x.name)}</b>${x.ok ? `<span class="m num s">${dtMs(x.ms)}</span>` : ''}</div><p class="m s">${esc(t)}</p>
${x.antworten.length ? `<ul>${x.antworten.map(a => `<li><span class="m s">${esc(a.typ)}</span><span class="num">${esc(a.wert)}</span></li>`).join('')}</ul>` : ''}
${x.roh ? `<button class="lk" data-m="nfroh" data-w="${i}" aria-expanded="${auf}">${auf ? 'Rohdaten ausblenden' : 'Rohdaten anzeigen'}</button>${auf ? `<pre class="kvt" tabindex="0" aria-label="Rohdaten von ${esc(x.name)}">${esc(x.roh.trim())}</pre><button class="btn" data-m="kop" data-w="${esc(x.roh.trim())}">Rohdaten kopieren</button>` : ''}` : ''}</div>`;
};
const nfTeil = l => {
  if (!admin() || S0.aufloesung.listen_dns === undefined) return ''; // älterer Kern
  if (NF.domain != l.domain) NF = { ...NF, domain: l.domain, typ: NFTYP.includes(l.typ) ? l.typ : 'A', lauf: false, l: null, roh: new Set() };
  return `<div class="ab nf"><h3>Fehlersuche</h3><p class="m s">Fragt einen DNS-Server direkt nach dieser Domain, ohne deine Listen und Regeln. Für die Geräte ändert sich nichts.</p>
<div class="nfw"><select class="feld" data-nf="ziel" aria-label="Welchen DNS-Server fragen">${optl([['alle', 'Alle vergleichen'], ...nfZiele().map((x, i) => [i, x.name + (x.aus ? ' (ausgeschaltet)' : '')])], NF.ziel)}</select><select class="feld" data-nf="typ" aria-label="Eintragsart">${optl(NFTYP.map(t => [t, t]), NF.typ)}</select></div>
<button class="btn" data-m="nfrage" style="width:100%" ${NF.lauf ? 'disabled' : ''}>${NF.lauf ? 'Fragt …' : 'Jetzt abfragen'}</button><div role="status">${(NF.l || []).map(nfZeile).join('')}</div></div>`;
};
document.addEventListener('change', e => { const k = e.target.dataset?.nf; if (k) NF[k] = e.target.value; });
Object.assign(MK, {
  nfrage: async () => {
    if (NF.lauf) return;
    const a = NF, alle = nfZiele(), l = a.ziel == 'alle' ? alle.filter(x => !x.aus) : [alle[+a.ziel]].filter(Boolean);
    a.lauf = true; a.l = null; a.roh = new Set(); rand();
    const erg = await Promise.all(l.map(async z => {
      try { return { ...await api('POST', 'dns-frage', { domain: a.domain, typ: a.typ, adresse: z.adresse, protokoll: z.protokoll }, 20000), name: z.name, typ: a.typ }; }
      catch (e) { return { ok: false, text: e.message, antworten: [], name: z.name, typ: a.typ }; }
    }));
    a.lauf = false; a.l = erg;
    if (S0 && NF === a && seite == 'log') { rand(); $('[data-m=nfrage]')?.focus({ preventScroll: true }); }
  },
  nfroh: w => { NF.roh.has(+w) ? NF.roh.delete(+w) : NF.roh.add(+w); rand(); $(`[data-m=nfroh][data-w="${+w}"]`)?.focus({ preventScroll: true }); }
});

// Wer die Adressen der Blocklisten auflöst
const listenDNS = () => {
  const a = S0.aufloesung, w = a.listen_dns; if (w === undefined) return '';
  const l = [['', 'Dieser Server selbst'], ...a.anbieter.map(x => [x.adresse, 'Über ' + x.name])];
  return ez('Adressen der Blocklisten auflösen', w ? 'Diese Anfragen laufen nicht durch deine Listen und stehen nicht im Protokoll. Antwortet der Anbieter nicht, fragt der Server sich selbst.' : 'Auch für diese Anfragen gelten deine Listen und Regeln. Im Protokoll siehst du sie nur mit „Auch Anfragen des Servers“.', `<select class="feld kurz" id="ldns" aria-label="Adressen der Blocklisten auflösen">${optl(l, l.some(x => x[0] == w) ? w : '')}</select>`);
};
document.addEventListener('change', e => {
  if (e.target.id != 'ldns' || !S0) return;
  const w = e.target.value, [f, r] = aufl(a => a.listen_dns = w);
  tu(f, w ? 'Blocklisten werden jetzt extern aufgelöst' : 'Der Server löst die Blocklisten jetzt selbst auf', r).then(ok => ok || alles());
});
