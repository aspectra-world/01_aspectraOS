# HTTPS für aspectraOS

*Einstellungen → System → HTTPS* (nur Administratoren). aspectraOS lauscht immer zusätzlich auf
Port 443 (`ASPECTRA_TLS_LISTEN`); er antwortet, sobald ein Zertifikat eingerichtet ist. Wechsel
greifen sofort, ohne Neustart.

| Art | Wofür | Was du tun musst |
|---|---|---|
| **Eigenes Zertifikat (Heimnetz)** | Zugriff im Heimnetz über Name, `name.local` oder IP | Einmal pro Gerät die aspectraOS-CA installieren (Download-Knopf, Anleitung für iOS, Android, Windows, macOS, Firefox im Dialog) |
| **Let's Encrypt** | Eine eigene Domain, die auf den Server zeigt | DNS-Eintrag und Portfreigabe 80 oder 443 im Router; das Zertifikat wird automatisch geholt und verlängert |
| **Hochladen** | Ein vorhandenes Zertifikat (z. B. Wildcard aus dem Router oder einer Firmen-CA) | Zertifikat mit Kette und privaten Schlüssel als PEM einfügen |

Optional leitet aspectraOS `http://` auf `https://` um. Ausnahmen: der CA-Download
(`/api/tls/ca.crt`, ohne Anmeldung – ein Gerät braucht ihn, bevor es HTTPS vertraut) und
`/api/health`. Erst einschalten, wenn HTTPS auf deinen Geräten ohne Warnung funktioniert.

## Eigene Zertifizierungsstelle

- ECDSA P-256, 10 Jahre gültig, liegt in `<Daten>/tls/` (Schlüssel `0600`). Der Schlüssel verlässt den Server nie.
- Das Serverzertifikat gilt 397 Tage (was Browser akzeptieren), enthält Servernamen, `.local`,
  `localhost` und alle IP-Adressen (ohne Docker-Brücken). aspectraOS prüft zweimal täglich und stellt
  bei neuer IP oder 30 Tage vor Ablauf ein neues aus.
- Über HTTPS gesetzte Anmelde-Cookies sind `Secure`; sie werden nie über http gesendet.

## Wandtablet

Der Wandtablet-Modus hält den Bildschirm wach (Screen Wake Lock). Browser erlauben das nur über
HTTPS – auf einem Wandtablet also am besten die CA installieren und die `https://`-Adresse öffnen.
