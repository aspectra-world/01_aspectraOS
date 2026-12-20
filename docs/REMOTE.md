# Fernzugriff über WireGuard am Router

aspectraOS braucht kein eigenes VPN, wenn dein Router (FRITZ!Box, OPNsense, pfSense, UniFi …)
schon WireGuard anbietet: Über das VPN ist dein Handy oder Laptop unterwegs im Heimnetz und
erreicht aspectraOS direkt. *Einstellungen → Fernzugriff* (Administratoren) hilft dabei:

- **So erreichst du aspectraOS:** alle Adressen des Servers (IP-Adressen zuerst, Namen,
  `.local`), jeweils zum Öffnen, Kopieren oder als **QR-Code** fürs Handy. Bei eingeschaltetem
  HTTPS die `https://`-Adressen. Oben steht, woher du gerade verbunden bist (Heimnetz/VPN oder Internet).
- **Nur aus Heimnetz und VPN erreichbar:** aspectraOS beantwortet dann nur Anfragen aus privaten
  Netzen (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10 für Tailscale/CGNAT, fc00::/7,
  Loopback, Link-Local) und optional weiteren Netzen in CIDR-Schreibweise. Alles andere bekommt
  eine Seite „Nur im Heimnetz“. Grundlage ist die echte Absenderadresse der Verbindung. Kommt die
  Anfrage über einen Reverse Proxy oder Tunnel (Nginx Proxy Manager, Traefik, Cloudflare Tunnel …),
  muss zusätzlich jede Adresse erlaubt sein, die er nennt (`CF-Connecting-IP`, `X-Forwarded-For`,
  `X-Real-IP`, `Forwarded`); nennt er keine lesbare, wird abgewiesen. Ein Proxy im Heimnetz macht
  Besucher aus dem Internet also nicht zu „Heimnetz“. *Fernzugriff* zeigt einen Hinweis, wenn die
  eigene Verbindung über einen Proxy läuft. Ausnahme: Let's-Encrypt-Prüfungen
  (`/.well-known/acme-challenge/`). Einschalten geht nur, wenn dein eigenes Gerät danach noch
  hineinkommt. Apps mit eigenem Port (Immich, Jellyfin …) sind davon nicht betroffen.
- **HTTPS über das VPN:** Unter *System → HTTPS* lassen sich weitere Namen ins eigene Zertifikat
  aufnehmen, z. B. `aspectra.fritz.box` – so meldet der Browser auch unter dem Router-Namen keine Warnung.

## Router einrichten

**FRITZ!Box (ab FRITZ!OS 7.50):** Internet → Freigaben → VPN (WireGuard) → „VPN-Verbindung
hinzufügen“ → „Vereinfachte Einrichtung“ → Einzelgerät. Den QR-Code mit der WireGuard-App scannen,
VPN einschalten, aspectraOS über die IP oder `name.fritz.box` öffnen.

**Andere WireGuard-Server:** Im Profil des Geräts bei `AllowedIPs` das Heimnetz eintragen (oder
`0.0.0.0/0`), als `DNS` den Router, damit lokale Namen auch unterwegs funktionieren. Die Firewall
muss Verkehr vom VPN-Netz zu aspectraOS (Port 80/443) erlauben.

`.local`-Namen (mDNS) werden nicht durch ein VPN geleitet – unterwegs die IP-Adresse oder den Namen aus dem Router nehmen.

**Nicht nötig:** Portfreigaben für aspectraOS im Router. Mit „Nur aus Heimnetz und VPN erreichbar“
wäre eine versehentliche Freigabe zusätzlich abgesichert.
