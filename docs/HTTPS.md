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

## Let's Encrypt über DNS-01

Modus „Let's Encrypt über DNS“: gültiges Zertifikat **ohne Portfreigabe**, auf Wunsch als
**Wildcard** (`home.example.de` und `*.home.example.de`). aspectraOS legt über die API des
DNS-Anbieters einen TXT-Eintrag `_acme-challenge…` an, wartet bis er bei 1.1.1.1 und 8.8.8.8
sichtbar ist (bis 6 Minuten), lässt Let's Encrypt prüfen und entfernt ihn wieder.

| Anbieter | Token |
|---|---|
| Cloudflare | API-Token mit „Zone → DNS → Bearbeiten“ für die Zone |
| Hetzner DNS | API-Token aus dns.hetzner.com |
| deSEC | Token aus „Token Management“ (TTL mind. 3600 s, Prüfung dauert etwas länger) |
| DuckDNS | Token von duckdns.org; Domain `name.duckdns.org` |

Der Token bleibt auf dem Server (Oberfläche zeigt „••••“). Erneuert wird automatisch 30 Tage vor
Ablauf (Prüfung alle 12 Stunden). Damit Geräte im Heimnetz den Namen finden, braucht der Router einen
DNS-Eintrag (z. B. Fritz!Box: „DNS-Rebind-Schutz“-Ausnahme und lokaler Eintrag) oder die Domain zeigt
öffentlich auf die interne IP.
