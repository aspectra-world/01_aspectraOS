# Push aufs Handy (Web Push)

aspectraOS schickt Benachrichtigungen direkt an Browser und Handys – ohne zusätzliche App.

## Einschalten

- **Administratoren:** *Einstellungen → Benachrichtigungen → Push aufs Handy*, wahlweise *Alles*
  (auch Systemmeldungen) oder *Nur Zuhause*.
- **Benutzer:** *Einstellungen → Konto*, immer *Nur Zuhause*.
- Voraussetzung: HTTPS (oder localhost). **iPhone/iPad:** aspectraOS in Safari über *Teilen → Zum
  Home-Bildschirm* hinzufügen und von dort öffnen (ab iOS 16.4).

„Nur Zuhause“ bekommt: Klingel, Anwesenheit, günstigster Strom, Timer, Wecker, Pakete, Drucke,
Bewegung, Stromausfall, Automationen. Welche Ereignisse überhaupt gemeldet werden, legt
*Benachrichtigungen → Ereignisse* fest.

## Technik

- RFC 8291 (aes128gcm, Ende-zu-Ende verschlüsselt) und RFC 8292 (VAPID, ES256). Der VAPID-Schlüssel wird
  beim ersten Aufruf erzeugt und bleibt auf dem Server.
- Zugestellt wird nur an bekannte Push-Dienste (Apple, Google/FCM, Mozilla, Microsoft) – keine
  beliebigen Adressen.
- Geräte, deren Abo der Push-Dienst als abgelaufen meldet (404/410), werden entfernt; Benutzer verlieren
  ihre Geräte beim Löschen des Kontos.
- Der Service Worker (`/sw.js`) zeigt nur Nachrichten an und öffnet beim Antippen die passende Seite; er
  speichert nichts zwischen.
