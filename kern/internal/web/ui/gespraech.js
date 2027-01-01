'use strict';
// Das Gespräch mit der KI. Ein Eintrag in kiV hat f (Frage), a (Antwort),
// r (Regelvorschläge) und solange nötig laeuft oder fehler.
let kiText = '';

const kiRegel = r => ({ tat: r.erlauben ? 'e' : 'b', art: r.domain ? 'dom' : 'kat', kat: r.kategorien || [], dienst: r.dienste || [], dom: r.domain || '', wer: r.fuer, von: r.von || '', bis: r.bis || '', tage: r.tage || [] });
const ohneHtml = h => { const t = document.createElement('template'); t.innerHTML = h; return t.content.textContent; };
// Damit Nachfragen wie „lieber ab 21 Uhr“ gehen, geht das letzte Stück Gespräch mit.
const kiVerlauf = () => kiV.filter(v => v.a).slice(-6).map(v => ({ frage: v.f, antwort: v.a + v.r.map(r => '\nVorschlag: ' + ohneHtml(satz(kiRegel(r)))).join('') }));

// Beispiele mit echten Namen. Es steht nur da, was die KI mit den erlaubten Daten auch beantworten kann.
const kiBeispiele = () => {
  const k = S0.ki_einstellung, mit = x => !k.ohne.includes(x), l = [], g = S0.gruppen.find(x => x.id == 'kinder') || S0.gruppen[0];
  const viel = D.filter(d => !d.neu && d.n && !SELBST(d)).sort((a, b) => b.n - a.n)[0];
  if (g && mit('gruppen')) l.push(['clock', 'Zeiten festlegen', `Gruppe ${g.name} soll ab 20 Uhr kein TikTok und YouTube mehr nutzen`]);
  if (viel && k.zahlen && mit('geraete')) l.push([viel.sy, 'Etwas verstehen', `Womit war ${viel.name} heute beschäftigt?`]);
  if (regeln.length > 1 && mit('regeln')) l.push(['regel', 'Aufräumen', 'Welche meiner Regeln überschneiden sich?']);
  l.push(['stop', 'Etwas sperren', 'Sperre Glücksspiel für alle Geräte'], ['shield', 'Umgehen verhindern', 'Wie verhindere ich, dass jemand den Blocker umgeht?']);
  return l.slice(0, 4);
};
const kiEintrag = (v, i) => `<div class="kiu"><p>${esc(v.f)}</p></div><div class="kia">${FI('spark', 'var(--acc)')}<div>${v.laeuft ? '<p class="kid" role="status"><span class="vh">Denkt nach</span><i></i><i></i><i></i></p>'
  : v.fehler ? `<p class="wauf">${esc(v.fehler)}</p><button class="btn" data-m="kinochmal" data-w="${i}">Noch einmal fragen</button>`
  : `<p>${esc(v.a)}</p>${v.r.map((r, j) => `<div class="kir"><div>${satz(kiRegel(r))}</div>${r.ok ? `<span class="an1">${I('ok')}Übernommen</span>` : `<button class="btn h" data-m="kiregel" data-w="${i}:${j}">Regel übernehmen</button>`}</div>`).join('')}`}</div></div>`;

function kiSeite() {
  setTimeout(kiNach);
  return `<div class="titel"><h1>KI fragen</h1>${kiV.length ? `<button class="btn" data-m="kineu" style="margin-left:auto" ${kiLauf ? 'disabled' : ''}>Neues Gespräch</button>` : ''}</div>
<div class="kig"><div class="kiv" ${kiV.length ? 'role="log" aria-label="Gespräch"' : ''}>${kiV.map(kiEintrag).join('') || `<div class="kil"><h2>Was möchtest du wissen oder ändern?</h2><p class="m">Schreib es so, wie du es jemandem sagen würdest. Schlägt die KI eine Regel vor, gilt sie erst, wenn du sie übernimmst.</p><div class="kib">${kiBeispiele().map(([sy, t, x]) => `<button data-m="kibsp" data-w="${esc(x)}">${I(sy)}<span><b>${t}</b><small>${esc(x)}</small></span></button>`).join('')}</div></div>`}</div>
<div class="kie"><div class="kief"><textarea id="kfrage" rows="1" maxlength="2000" placeholder="${kiV.length ? 'Nachfragen oder etwas Neues' : 'Deine Frage'}" aria-label="Deine Frage"></textarea><button class="btn h" data-m="kifrag" aria-label="Frage senden" ${kiLauf ? 'disabled' : ''}>Fragen</button></div><p class="m s"><button class="lk kivk" data-m="kivor">Zeig mir, was gesendet wird</button><span class="kith">Umschalt und Eingabe für eine neue Zeile</span></p></div></div>`;
}
// Der Entwurf übersteht das Neuzeichnen, das Feld wächst mit.
function kiHoch(f) { f.style.height = 'auto'; f.style.height = Math.min(f.scrollHeight, 180) + 'px'; }
function kiNach() { const f = $('#kfrage'); if (!f) return; if (f.value != kiText) { f.value = kiText; f.setSelectionRange(kiText.length, kiText.length); } kiHoch(f); }
const kiUnten = () => { const h = $('#haupt'); if (seite == 'ki') h.scrollTop = h.scrollHeight; };

async function kiFrage(f) {
  if (!f || kiLauf) return;
  const verlauf = kiVerlauf(), v = { f, a: '', r: [], laeuft: true };
  kiV.push(v); kiLauf = true; kiText = ''; if (seite == 'ki') { alles(); kiUnten(); }
  try { const r = await api('POST', 'ki/fragen', { frage: f, verlauf }); v.a = r.antwort || 'Die KI hat nichts geantwortet.'; v.r = r.regeln || []; } catch (e) { v.fehler = e.message || 'Das hat nicht geklappt.'; }
  v.laeuft = false; kiLauf = false; if (S0 && seite == 'ki') { alles(); kiUnten(); $('#kfrage')?.focus({ preventScroll: true }); }
}

// Rechte Spalte: was die KI sieht
const kiRand = () => {
  const k = S0.ki_einstellung, a = kiKat(S0.ki_anbieter), da = (an, t) => `<li class="${an ? '' : 'aus'}">${I(an ? 'ok' : 'x')}<span>${t}</span></li>`;
  return `<h2>Was die KI sieht</h2><p class="m" style="margin:6px 0 18px">Mit jeder Frage geht dieses Wissen an ${a.id == 'eigen' ? 'deinen KI-Dienst' : esc(a.name)}, damit die Antwort zu deinem Netz passt.</p>
<ul class="kiw">${KIDATEN.filter(x => x[0] != 'grund').map(([id, t]) => da(!k.ohne.includes(id), t)).join('')}${da(k.zahlen, 'Nutzungszahlen von heute')}${da(k.domains, 'Meistgefragte Domains von heute')}</ul>
<div class="ab"><h3>Namen</h3><p class="m">${k.anonym ? 'Sie sieht „Gerät 1“ statt des echten Namens. In der Antwort setzt dieser Server den echten wieder ein.' : 'Deine Geräte, Gruppen und Netze gehen mit ihren echten Namen mit.'}</p></div>
<div class="ab"><div class="pr"><span>Modell</span><span class="fz">${esc(k.modell)}</span></div></div>
<button class="btn" data-m="kivor" style="width:100%;margin-bottom:9px">Zeig mir, was gesendet wird</button><button class="btn" data-m="kiein" style="width:100%">Ändern, was die KI sieht</button>`;
};

Object.assign(MK, {
  kibsp: w => { kiText = w; kiNach(); $('#kfrage').focus(); },
  kineu: () => { kiV = []; kiText = ''; alles(); $('#kfrage')?.focus(); },
  kinochmal: w => { const [v] = kiV.splice(+w, 1); kiFrage(v.f); },
  kifrag: () => kiFrage($('#kfrage').value.trim()),
  kiein: () => { einT = 'ki'; geh('einst'); },
  kivor: () => { kvFrage = $('#kfrage')?.value.trim() || kiV.at(-1)?.f || kiBeispiele()[0][2]; kvText = ''; waehle('kiv'); MK.kvor(); },
  async kvor() { const f = $('#kvfrage').value.trim(); if (!f) return; kvFrage = f; try { kvText = (await api('POST', 'ki/vorschau', { frage: f, verlauf: kiVerlauf() })).text; } catch (e) { schlecht(e.message); return; } if (wahl == 'kiv') kNeuZeichnen(); }
});
document.addEventListener('input', e => { if (e.target.id == 'kfrage') { kiText = e.target.value; kiHoch(e.target); } });
document.addEventListener('keydown', e => { if (e.target.id == 'kfrage' && e.key == 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); MK.kifrag(); } });
