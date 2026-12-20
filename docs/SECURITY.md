# Sicherheit und Zugang

## Bestätigung in zwei Schritten (TOTP)

*Einstellungen → Konto*: „Einschalten“, QR-Code mit einer Authenticator-App scannen (Aegis, 2FAS,
Google/Microsoft Authenticator, 1Password …), Code eingeben. Danach erscheinen **10
Wiederherstellungscodes** (je einmal gültig) – nur dieses eine Mal.

- Anmeldung: Passwort, dann 6-stelliger Code oder ein Wiederherstellungscode. Der Zwischenschritt gilt
  5 Minuten und 5 Versuche; Fehlversuche zählen zur Anmeldesperre.
- Codes: RFC 6238 (SHA-1, 30 s, 6 Stellen), ±30 s Toleranz, ein Code gilt nur einmal.
- Ausschalten und neue Codes nur mit Passwort. Hat jemand sein Handy verloren, setzt ein Administrator
  unter *Einstellungen → Benutzer → 2FA* zurück.

## Passkeys

*Einstellungen → Konto → Passkeys*: Anmeldung mit Face ID, Fingerabdruck, Geräte-PIN oder
Sicherheitsschlüssel, ohne Passwort und ohne Code. Voraussetzung des Browsers: **HTTPS mit einem
Namen** (z. B. `https://aspectra.local` oder deine Domain), keine IP-Adresse; ein Passkey gilt für
genau diesen Namen. Auf dem Anmeldebildschirm „Mit Passkey anmelden“.

## Gastzugang

*Einstellungen → Gastzugang*: ein Link (mit QR-Code) für Babysitter, Besuch oder Putzhilfe.

- **Bereich:** eine Wandtablet-Ansicht (sie sieht und schaltet, was darauf ist) oder einzelne Geräte.
- **Gültigkeit:** 4 Stunden bis 30 Tage; „Beenden“ sperrt den Link sofort, auch auf offenen Geräten.
- Gäste haben eigene Cookies (`aspectra_guest`), ersetzen also nie die Sitzung eines Familienmitglieds.
- Der Server lässt für Gäste nur eine feste Liste von Endpunkten zu; alles andere antwortet 401.
  Server-, Docker-, Drucker-, App-, Musik-, Paket- und Grundriss-Widgets werden aus der Gast-Ansicht
  entfernt. Der Token steht nach dem Öffnen nicht mehr in der Adresszeile.
- Gäste bekommen nur die Daten der Widgets, die auf ihrer Ansicht stehen, sonst 403: Listen nur die
  dort gewählten, Termine nur mit Kalender- oder Nova-Widget (mit nur der Müllabfuhr nur die
  Abholtermine), Putzplan, Essensplan, Strompreis, Abfahrten und Wetter nur mit ihrem Widget.
  Gäste für einzelne Geräte sehen und schalten nur diese Geräte.

## Zertifikate über DNS-01

Siehe [HTTPS.md](HTTPS.md#lets-encrypt-über-dns-01).
