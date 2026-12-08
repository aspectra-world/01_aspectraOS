# Benachrichtigungen und Automationen

## Benachrichtigungen

*Einstellungen → Benachrichtigungen* (Administratoren). aspectraOS meldet Ereignisse an einen oder
mehrere Kanäle:

| Kanal | Was einzutragen ist |
|---|---|
| **ntfy** (empfohlen) | Server (Standard `https://ntfy.sh` oder eigener) und ein schwer zu erratendes Thema; in der ntfy-App dasselbe Thema abonnieren. Optional Zugangstoken. |
| **Gotify** | Adresse und App-Token. |
| **E-Mail** | SMTP-Server, Port 587 (STARTTLS) oder 465 (TLS), Benutzer, Passwort, Absender, Empfänger. |
| **Webhook** | Adresse; JSON-POST `{event, level, title, body, key, at}`. Mit Geheimnis signiert: Header `X-Aspectra-Signature: sha256=<HMAC>`. |

Ereignisse (einzeln schaltbar): Update fehlgeschlagen/erfolgreich, Container abgestürzt oder
ungesund, Speicher über 90 %, Druck fertig/fehlgeschlagen, Docker-Host weg/wieder da, Backup
fehlgeschlagen/erfolgreich, Dienst nicht erreichbar/wieder da (Uptime), Bewegung an gewählten
Meldern (mit Kamerabild des gleichen Geräts als ntfy-Anhang).

- **Ruhezeit:** nur Fehler kommen durch.
- **Drosselung:** gleiche Meldung höchstens alle 10 Minuten, Bewegung je Melder alle 2 Minuten.
- Ein absichtlich gestoppter Container (Stopp/Kill/Update) gilt nicht als Absturz.
- Passwörter und Tokens bleiben auf dem Server; die Oberfläche zeigt „••••“.
- **Push aufs Handy** ohne zusätzliche App: siehe [PUSH.md](PUSH.md). Neue Ereignisse ab 0.11: Timer
  abgelaufen, Wecker klingelt, Paket wird heute zugestellt, Paket zugestellt.

## Automationen

*Einstellungen → Automationen*: Regeln „Wenn … (nur wenn …) dann …“. Sie laufen im Daemon, auch
ohne offenen Browser, nacheinander und ohne sich selbst zu überholen.

- **Auslöser:** Uhrzeit (mit Wochentagen), Ereignis (siehe oben, plus „Druck fertig und Düse
  abgekühlt“; optional nur für einen Drucker/Container), Gerätezustand (Entität wechselt auf Wert).
- **Bedingungen:** Gerät ist in Zustand, Uhrzeit zwischen.
- **Aktionen:** Gerät schalten (aspectra Home), Benachrichtigung (Platzhalter `{title}` `{body}`
  `{key}`), Container starten/stoppen/neu starten, Wandtablets abdunkeln/wecken, warten (bis 1 h).
- Vorlagen: Drucker nach dem Druck aus, Wandtablet nachts, abgestürzten Container neu starten,
  Licht bei Bewegung.
- Jede Ausführung steht im Audit-Log (Benutzer „automation“), das Ergebnis der letzten in der Liste.
