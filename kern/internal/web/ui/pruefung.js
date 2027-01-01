// Anzeige und Test der DNS-Server, auf die sich dieser hier verlässt
let DT = null, dtLauf = false;
const dtFrisch = 5 * 6e4;
const dtMs = x => x.toLocaleString(LOC, { maximumFractionDigits: x < 10 ? 1 : 0 }) + ' ms';
const dtName = x => x.art == 'gemeinsam' ? 'Gemeinsame Adresse' : x.name;
const dtUnter = x => ({ selbst: 'Fragt die zuständigen Server im Internet', anbieter: protName(x) + ', ' + x.adresse + (x.ersatzweise ? `, ${PROT[x.protokoll][0]} kommt gerade nicht durch, ersatzweise über ${x.protokoll == 'h3' ? 'HTTPS' : 'TLS'}` : '') + (x.an ? '' : ', wird nicht benutzt'), server: x.adresse, gemeinsam: x.adresse + (x.name ? ', beantwortet ' + x.name : '') })[x.art];
const dtStand = x => !x.geprueft ? ['g', 'Nicht geprüft'] : x.ok ? ['', dtMs(x.ms)] : [x.an ? 'b' : 'w', x.text];
const dtZeilen = l => { const m = Math.max(1, ...l.map(x => x.ms)); return l.map(x => { const [p, t] = dtStand(x); return `<div class="dtz ${x.geprueft && !x.ok ? 'aus' : ''}"><i class="p ${p}"></i><span><b>${esc(dtName(x))}</b><small>${esc(dtUnter(x))}</small></span><span class="num dtw">${esc(t)}</span><span class="bar"><i style="width:${x.ok ? Math.max(2, x.ms / m * 100) : 0}%"></i></span></div>`; }).join(''); };
const dtKnopf = () => `<button class="btn" data-m="dtest" ${dtLauf ? 'disabled' : ''}>${dtLauf ? 'Testet …' : 'Jetzt testen'}</button>`;
const dtWann = () => { const d = DT && zeitp(DT.zeit); return d ? 'Zuletzt getestet ' + wann1(d) + '.' : dtLauf ? 'Wird gerade getestet.' : 'Noch nicht getestet.'; };
const dtUrteil = l => {
  const weg = l.filter(x => x.an && x.geprueft && !x.ok);
  return !l.length ? ['g', dtLauf ? 'Wird getestet' : 'Noch nicht getestet'] : weg.length ? ['b', weg.length == 1 ? dtName(weg[0]) + ' antwortet nicht' : weg.length + ' antworten nicht'] : ['', 'Alle antworten'];
};
// Teil für die Seiten „Auflösung“ und „Server“
const dtTeil = (arten, titel, text) => {
  const l = (DT?.zeilen || []).filter(x => arten.includes(x.art)), [p, u] = dtUrteil(l);
  return `<div class="ein dt"><div class="dtk"><div><h2>${titel}</h2><p class="m">${text}</p></div>${dtKnopf()}</div><p class="dtu" role="status"><i class="p ${p}"></i><b>${esc(u)}</b><span class="m s">${dtWann()}</span></p>${dtZeilen(l)}</div>`;
};
// Kachel auf der Übersicht
const dtKachel = () => {
  const l = (DT?.zeilen || []).filter(x => x.an), [p, u] = dtUrteil(l);
  return `<section class="dtka"><div class="fh"><h2>DNS-Server</h2><button class="lk" data-m="dtest" ${dtLauf ? 'disabled' : ''}>${dtLauf ? 'Testet …' : 'Testen'}</button></div><p class="dtu"><i class="p ${p}"></i><b>${esc(u)}</b></p>${dtZeilen(l)}</section>`;
};
async function dtTeste(nurAn) {
  if (dtLauf) return; dtLauf = true; dtZeig();
  try { DT = await api('POST', 'dns-test', { nur_an: nurAn }, 20000); } catch (e) { if (S0 && !nurAn && e.message) schlecht(e.message); } finally { dtLauf = false; dtZeig(); }
}
const dtZeig = () => { if (S0 && ['start', 'aufl', 'server'].includes(seite) && !beschaeftigt()) { alles(true); if (seite == 'server') haZeig(); } };
async function dtOeffne() {
  if (!admin()) return;
  try { DT ??= await api('GET', 'dns-test'); } catch { return; }
  if (Date.now() - (zeitp(DT.zeit) || 0) > dtFrisch) dtTeste(true); else dtZeig();
}
const DM = { dtest: () => dtTeste(false), stil: w => { stilSetze(w); $$('[data-m=stil]').forEach(b => b.setAttribute('aria-checked', b.dataset.w == w)); } };