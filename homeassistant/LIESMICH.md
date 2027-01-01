# Zeronado in Home Assistant

[zeronado.yaml](zeronado.yaml) bringt Sensoren, Schalter und Meldungen von Zeronado in Home Assistant. Es ist keine zusätzliche Integration nötig.

## Einrichten

1. **Schlüssel anlegen.** Lege in der Oberfläche von Zeronado unter „Zugang für Programme (API und MCP)“ zwei Schlüssel an: einen mit „Nur lesen“ für die Sensoren und einen mit „Lesen und ändern“ für die Schalter. Jeder wird nur einmal angezeigt. Der zweite darf fast alles, was ein Admin darf.

2. **Schlüssel eintragen.** In `secrets.yaml` von Home Assistant, das Wort `Bearer` gehört dazu:

   ```yaml
   zeronado_lesen: "Bearer dnsb_ERSTER_SCHLUESSEL"
   zeronado_schalten: "Bearer dnsb_ZWEITER_SCHLUESSEL"
   zeronado_webhook: "EINE_LANGE_ZUFAELLIGE_ZEICHENFOLGE"
   zeronado_kind_webhook: "EINE_ANDERE_ZUFAELLIGE_ZEICHENFOLGE"
   ```

3. **Pakete einschalten**, falls noch nicht geschehen. In `configuration.yaml`:

   ```yaml
   homeassistant:
     packages: !include_dir_named packages
   ```

4. **Datei anpassen.** Kopiere `zeronado.yaml` nach `config/packages/` und ersetze darin die Adresse sowie `GERAET`, `KONTO` und bei Bedarf `kinder`. Was du nicht brauchst, löschst du.

5. In Home Assistant die Konfiguration prüfen und danach neu starten.

Zeronado lässt nur Geräte aus den erlaubten Netzen zu. Steht Home Assistant in einem anderen Netz, muss es dort eingetragen sein.

## Kennungen finden

Die Kennungen von Geräten, Gruppen und Zeitkonten stehen in `/api/stand`. In PowerShell:

```powershell
$s = Invoke-RestMethod http://192.168.1.5:8080/api/stand -Headers @{ Authorization = 'Bearer dnsb_ERSTER_SCHLUESSEL' }; $s.geraete | Format-Table id, name; $s.gruppen | Format-Table id, name; $s.kinder.zeiten | Format-Table id, name
```

Sperren lassen sich nur Geräte, die in Zeronado schon einen Namen haben.

## Was es gibt

| In Home Assistant | Weg | Inhalt |
|---|---|---|
| Blockiert, Anfragen, Anteil, offene Bitten, Restzeit | `GET /api/stand` | |
| Schalter „Zeronado Schutz“ | `POST /api/pause` | `{"minuten": 30}`, 0 beendet, höchstens 10080 |
| Schalter „Internet Mia“ | `POST /api/geraete/{id}/schutz` | `{"gesperrt": true}` |
| nur für ein Gerät pausieren | `POST /api/geraete/{id}/schutz` | `{"minuten": 30}` |
| Schalter „Internet-Pause Kinder“ | `POST /api/ruhe` | `{"ziel": "g:kinder", "minuten": 60}`, 0 beendet, höchstens 600 |
| Taste „15 Minuten geben“ | `POST /api/zeiten/{id}/bonus` | `{"geraet": "…", "minuten": 15}`, 1440 hebt die Grenze heute auf |

Ziele sind `alle`, `g:<Gruppe>` und `d:<Gerät>`. Unbekannte Felder lehnt der Server ab. Läuft etwas schief, antwortet er mit `{"fehler": "…"}`, und Home Assistant schreibt den Statuscode in sein Protokoll.

Mit mehreren gekoppelten Servern gehört die Adresse des Hauptservers in die Datei. Nebenserver nehmen Schalter und Sperren nicht an.

In Automationen gehen die Befehle auch direkt, zum Beispiel beim Abendessen:

```yaml
actions:
  - action: rest_command.zeronado_internet_pause
    data:
      ziel: "g:kinder"
      minuten: 45
```

## Meldungen empfangen

Trage in Zeronado beim Versandweg „Webhook“ diese Adresse ein, genau so, mit `{geheim}`:

```
http://ADRESSE_VON_HOME_ASSISTANT:8123/api/webhook/{geheim}
```

Als Geheimnis hinterlegst du denselben Wert wie bei `zeronado_webhook`. Dann schick eine Testnachricht. Kommt nichts an, obwohl Zeronado Erfolg meldet, stimmt meist das Geheimnis nicht: Home Assistant antwortet auch bei unbekannten Webhooks mit „OK“.

Jede Meldung ist ein JSON mit diesen Feldern:

| Feld | Inhalt |
|---|---|
| `art` | `neues_geraet`, `umgehung`, `wunsch`, `zeit`, `aufloesung`, `server`, `liste`, `fassung`, `wochenbericht` oder `test` |
| `titel`, `text` | fertiger Wortlaut |
| `zeit` | Zeitpunkt |
| `geraet`, `name` | Kennung und Name, falls es um ein Gerät geht |
| `anzahl` | mehr als 1, wenn Meldungen zusammengefasst sind |
| `domain` | nur, wenn du die Weitergabe von Domains eingeschaltet hast |

Nur bei bestimmten Meldungen etwas tun:

```yaml
conditions:
  - condition: template
    value_template: "{{ trigger.json.art == 'umgehung' }}"
```

## Vorwarnung fürs Kind

Bevor ein Zeitkonto sperrt, kann Zeronado dem Kind Bescheid sagen, zum Beispiel „Noch 10 Minuten“. Ohne Home Assistant geht das über ein eigenes ntfy-Thema auf dem Handy des Kindes, mit Home Assistant auch als Durchsage oder als Nachricht auf dem Fernseher.

So geht es mit Home Assistant:

1. Lege in Zeronado bei der Vorwarnung einen Empfänger für das Gerät oder die Gruppe an, Weg „Webhook“, Adresse wie oben mit `{geheim}`.
2. Hinterlege als Geheimnis den Wert von `zeronado_kind_webhook`. Nimm nicht den Webhook der Eltern, sonst laufen deren Meldungen beim Kind auf.
3. Ersetze in `zeronado.yaml` die Entitäten bei „Vorwarnung fürs Kind“ und schick eine Testnachricht.

| Feld | Inhalt |
|---|---|
| `art` | `vorwarnung` oder `test` |
| `titel`, `text` | fertiger Wortlaut |
| `zeit` | Zeitpunkt des Versands |
| `minuten` | so lange noch |
| `grund` | `zeit`: die Minuten gehen zu Ende, `uhrzeit`: das Zeitfenster endet |
| `konto` | Name des Zeitkontos |
| `geraet`, `name` | Kennung und Name des Geräts |

Gewarnt wird nur, wenn das Gerät gerade genutzt wird, und je Schwelle einmal. Bekommt das Kind mehr Zeit oder beginnt ein neues Zeitfenster, gelten die Schwellen wieder. Die Ruhezeit der Eltern gilt hier nicht.

**Was das nicht kann:**

- Zeronado beantwortet nur Namensanfragen. Er kann nichts auf dem Bildschirm einblenden. Die Vorwarnung braucht deshalb immer einen anderen Weg: ntfy-App, Lautsprecher oder Fernseher mit passender Integration.
- Läuft beim Ende der Zeit schon ein Video oder ein Spiel, kann es weiterlaufen, bis die App den nächsten Namen nachschlägt. Die Sperre verhindert neue Verbindungen, bestehende trennt sie nicht.
- Die Minuten sind aus den Anfragen geschätzt. „Noch 10 Minuten“ kann um ein paar Minuten danebenliegen.
## Gut zu wissen

- Die Werte sind bis zu eine Minute alt. Nach einem Schalter wird sofort neu gelesen.
- Die Schalter richten sich nach den Entitäten, die Home Assistant aus den Namen bildet, etwa `binary_sensor.zeronado_schutz_pausiert`. Benennst du sie um, passe auch die Schalter an.
- Über `http://` gehen die Schlüssel unverschlüsselt durchs Heimnetz.

Schreibweise geprüft am 31.12.2026 an der Dokumentation von Home Assistant: [RESTful](https://www.home-assistant.io/integrations/rest/), [RESTful Command](https://www.home-assistant.io/integrations/rest_command/), [Template](https://www.home-assistant.io/integrations/template/), [Webhook](https://www.home-assistant.io/triggers/webhook/), [tts.speak](https://www.home-assistant.io/actions/tts.speak/), [notify.send_message](https://www.home-assistant.io/actions/notify.send_message/), [LG webOS](https://www.home-assistant.io/integrations/webostv/), [Android TV](https://www.home-assistant.io/integrations/nfandroidtv/), [Pakete](https://www.home-assistant.io/docs/configuration/packages/). In einem laufenden Home Assistant ist die Datei noch nicht erprobt.
