# Dateien (Nextcloud / WebDAV)

Die App **Dateien** im Dock zeigt jedem Benutzer seine **eigene** Nextcloud (oder einen anderen
WebDAV-Speicher). Es werden keine Konten automatisch angelegt.

**Verbinden:**
- *Mit Nextcloud anmelden* (empfohlen): Adresse eingeben, im neuen Fenster bei Nextcloud anmelden und
  „Zugriff gewähren“. aspectraOS erhält über den Nextcloud-Login-Flow v2 ein eigenes App-Passwort.
- *Von Hand:* Nextcloud-Adresse, Benutzer, App-Passwort – oder eine beliebige WebDAV-Adresse.
- „Trennen“ vergisst die Zugangsdaten und widerruft bei Nextcloud das App-Passwort.

**Können:** Ordner durchsuchen, Vorschaubilder (Nextcloud), Bilder/Videos/Audio/PDF ansehen,
herunterladen, hochladen (mehrere Dateien, Ziehen & Ablegen, Fortschritt, Nachfrage vor Ersetzen),
Ordner anlegen, umbenennen/verschieben, löschen (Nextcloud: in den Papierkorb), Link teilen
(Nextcloud, nur lesen, 14 Tage gültig), Speicherbelegung.

**Sicherheit:** Das App-Passwort bleibt auf dem Server; der Browser spricht nur mit aspectraOS. Pfade
werden geprüft (kein `..`), Inline-Anzeige nur für Bilder, Video, Audio, PDF und Text, immer mit
`Content-Security-Policy: sandbox`. Wer die App sehen darf, legt *Einstellungen → Apps & Freigaben* fest.
