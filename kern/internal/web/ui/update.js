'use strict';
// Neue Versionen: Hinweis, Knopf und für Docker der passende Befehl.
let upLauf = false;
const upSkript = 'bash -c "$(curl -fsSL https://github.com/Zerogust/zeronado/releases/latest/download/installieren.sh)"';
const upDocker = b => `docker pull ${b} && docker stop zeronado && docker rm zeronado && docker run -d --name zeronado --network host${b.endsWith(':dhcp') ? ' --cap-add NET_RAW' : ''} --restart unless-stopped -v zeronado:/daten ${b}`;

function upWeg(u) {
  if (u.art == 'knopf') return '';
  if (u.art == 'docker') return `<p class="m" style="margin-top:12px">Mit Compose, im Ordner deiner compose.yaml:</p>${kopBox('docker compose pull && docker compose up -d', 'Befehl für Compose')}<p class="m" style="margin-top:12px">Ohne Compose, wenn du Zeronado wie in der Anleitung gestartet hast:</p>${kopBox(upDocker(u.abbild), 'Befehl für Docker')}<p class="m s" style="margin-top:10px">Deine Einstellungen liegen im Volume und bleiben erhalten.</p>`;
  return `<p class="m" style="margin-top:12px">Auf Proxmox geht es mit dem Installationsbefehl, in der Shell des Proxmox-Servers. Wähle dort „Aktualisieren“:</p>${kopBox(upSkript, 'Befehl für Proxmox')}`;
}
function upTeil() {
  const u = S0.aktualisierung; if (!u) return '';
  const g = zeitp(u.geprueft), l = u.letztes, laeuft = upLauf || u.laeuft;
  const text = laeuft ? 'Wird aktualisiert. DNS ist dabei einige Sekunden weg.' : u.neu ? `Version ${esc(u.neueste)} ist da.` : u.fehler ? esc(u.fehler) : g ? `Das ist die neueste Version. Zuletzt nachgesehen ${wann1(g)}.` : 'Noch nicht nachgesehen.';
  return `<div class="ein" style="padding-top:0" id="update"><h2>Updates</h2>${ez('Version ' + esc(u.version), text, `<div class="kn">${u.neu && u.art == 'knopf' ? `<button class="btn h" data-m="upan" data-sicher="Jetzt aktualisieren?" ${laeuft ? 'disabled' : ''}>${laeuft ? 'Läuft …' : 'Aktualisieren'}</button>` : `<button class="btn" data-m="upsuch" ${laeuft ? 'disabled' : ''}>Jetzt nachsehen</button>`}</div>`)}
${u.neu ? `<p class="m s" style="margin:10px 0 0"><a href="${esc(u.seite)}" target="_blank" rel="noopener noreferrer">Was ist neu?</a>${HA?.gekoppelt ? ' Aktualisiere zuerst den Nebenserver, danach den Hauptserver.' : ''}</p>${upWeg(u)}` : ''}
${l && !l.laeuft && !l.ok ? `<p class="hold" style="margin-top:12px">Das letzte Update hat nicht geklappt: <span translate="no">${esc(l.text)}</span></p>` : ''}
${ez('Täglich nach Updates sehen', 'Fragt einmal am Tag bei GitHub nach. Installiert wird nie von selbst.', sw(u.taeglich, 'uptag', '', 'Täglich nach Updates sehen'))}</div>`;
}
const upSteht = w => { const u = S0.aktualisierung; if (u?.neu) w(2, 'server', `Version ${esc(u.neueste)} ist da`, 'Du benutzt Version ' + esc(u.version) + '.', '<button class="lk" data-s="server">Ansehen</button>'); };

Object.assign(MK, {
  uptag: () => tu(() => api('PUT', 'aktualisierung', { taeglich: !S0.aktualisierung.taeglich }), 'Gespeichert'),
  async upsuch(w, b) {
    b.disabled = true; b.textContent = 'Sieht nach …';
    try { const u = await api('POST', 'aktualisierung/pruefen', {}, 40000); await lade(); sag(u.neu ? `Version ${u.neueste} ist da` : 'Das ist die neueste Version'); } catch (e) { if (e.message) schlecht(e.message); }
    alles();
  },
  async upan() {
    const alt = S0.server.seit, vor = S0.aktualisierung.letztes?.zeit;
    if (!await tu(() => api('POST', 'aktualisierung'))) return;
    upLauf = true; liveAn = false; alles(); sag('Das Update läuft …');
    let ende = 'Der Server meldet sich nicht zurück. Sieh auf dem Gerät nach.', gut = false;
    // Ein langsamer Anschluss braucht für das Laden einige Minuten.
    for (let i = 0; i < 300; i++) {
      await new Promise(r => setTimeout(r, 2000));
      try { await lade(); } catch { continue; } // startet gerade neu
      const l = S0.aktualisierung?.letztes; if (!l || l.laeuft || l.zeit == vor) continue;
      gut = l.ok; ende = gut ? 'Aktualisiert, Version ' + l.nach + ' läuft' : 'Das Update hat nicht geklappt'; break;
    }
    upLauf = false; liveAn = true;
    if (gut && S0.server.seit != alt) { sag(ende); setTimeout(() => location.reload(), 1500); return; } // neue Oberfläche holen
    alles(); gut ? sag(ende) : schlecht(ende);
  },
});
