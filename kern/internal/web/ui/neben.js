'use strict';
// Zwei Server: Die Kopfzeile nennt die Rolle. Am Nebenserver sind alle
// Bedienelemente gesperrt, deren Werte vom Hauptserver kommen.
const neben = () => S0?.server_rolle?.rolle == 'neben';
const NATTR = 'pause pausew gp gs gneu gbearb gsave gdel fr weg ja nein nr nk nd ran save del li lk kn url lweg mo anb anbp vor aweg ss lo e'.split(' ');
const NTUN = 'lq ltu ltr ltw ltz aschnell atempo aordne ean gneu gsp gweg gz di dk dzeit akat aeigen nneu nsp nweg ename weiter erl lsch nutzaus pfja pfnein pfweg pfjetzt k_neu k_an k_sp k_weg k_plus k_zurueck k_schalt k_filt k_fchip k_lern k_lsp k_lweg k_umg k_frist k_seite k_nimm k_vorl kiregel kiauf mwjetzt rvorl kiaus kisp kif kid prfrei sffrei gvja vlz ass sich impja wdabei wblock baus apb apw'.split(' ');
const NFELD = 'ldns lurl awart pfmod aname aip aprot atls enn enz wed wea ern sichf bausn impf'.split(' ');
const NSPERRE = [...NATTR.map(x => `button[data-${x}],select[data-${x}],input[data-${x}]`), ...NTUN.map(x => `[data-m="${x}"]`), ...NFELD.map(x => '#' + x),
  ...['betrug', 'waechter'].flatMap(x => [`[data-x^="${x}|"]`, `[data-m="xan"][data-w^="${x}|"]`, `[data-m="xl"][data-w^="${x}|"]`])].join();
const NFORM = ['geraete', 'gruppen', 'netz', 'regeln', 'kinder', 'listen'];
function nebenSperre() {
  if (!neben()) return;
  const zu = e => { if (!e.disabled) e.disabled = true; e.classList.add('gsp'); if (e.type == 'file') e.parentElement.classList.add('gsp'); };
  const l = $$(NSPERRE); l.forEach(zu);
  // Formulare lassen sich ansehen, aber nicht ausfüllen.
  if (NFORM.includes(seite) && wahl && wahl != 'konto' && (form || seite == 'regeln')) $$('#seite :is(button,input,select,textarea):not([data-zu])').forEach(zu);
  const b = $('#nban'); if (!b) return;
  b.hidden = seite != 'dienste' && !l.some(e => $('#haupt').contains(e)) && !$('#seite .gsp');
  const a = b.querySelector('a'); if (a) a.href = S0.server_rolle.oberflaeche + '/' + location.hash;
}
new MutationObserver(nebenSperre).observe($('#app'), { childList: true, subtree: true });
const nebenBanner = () => {
  if (!neben()) return '';
  const r = S0.server_rolle;
  return `<div id="nban" class="nban" hidden>${I('schloss')}<p><b>Eingestellt wird am Hauptserver ${esc(r.haupt)}.</b> Du bist auf dem Nebenserver ${esc(r.name)}. Er übernimmt alles von dort, Ausgegrautes kannst du hier nur ansehen.</p>${/^https?:/.test(r.oberflaeche) ? `<a class="btn h" href="${esc(r.oberflaeche)}/">Am Hauptserver öffnen</a>` : ''}</div>`;
};
// Schild in der Kopfzeile
function nebenKopf() {
  const r = S0.server_rolle, k = $('#srvk'); k.hidden = !r?.rolle; if (k.hidden) return;
  const haelt = r.halter && r.halter == r.name, neu = `${I('server')}<span><b>${esc(r.name)}</b><small>${r.rolle == 'haupt' ? 'Hauptserver' : `Nebenserver<em> von ${esc(r.haupt)}</em>`}${haelt ? '<em>, antwortet gerade</em>' : ''}</small></span>`;
  k.className = 'srvk ' + r.rolle; k.disabled = !admin();
  k.title = `Hauptserver ist ${r.haupt}.` + (r.halter ? ` Die gemeinsame Adresse beantwortet gerade ${r.halter}.` : '');
  k.setAttribute('aria-label', `${r.name}, ${r.rolle == 'haupt' ? 'Hauptserver' : 'Nebenserver'}. ${k.title}`);
  if (k._t != neu) { k.innerHTML = neu; k._t = neu; }
}