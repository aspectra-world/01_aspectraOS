# aspectraOS -- Docker- und App-Update-Management

Diese Datei ist eine verbindliche Ergänzung zum Master-Prompt.
Integriere sämtliche Anforderungen in die aspectraOS-Architektur und das
Webinterface. Updates sind ein Kernbestandteil und dürfen nicht nur als
UI-Mockup umgesetzt werden.

## 1. Zentrale Update-Übersicht

Erstelle einen eigenen Menüpunkt **„Updates"** mit: - Anzahl verfügbarer
Updates. - Getrennter Anzeige für aspectraOS, Docker Engine, Docker
Compose, App-Images und installierte Apps. - Installierter und
verfügbarer Version. - Zeitpunkt der letzten Prüfung. - Update-Verlauf
mit Status und Fehlerdetails. - Einzelupdate und „Alle aktualisieren". -
Fortschritt mit aktuellen Schritten und verständlichen Fehlermeldungen.

Die Oberfläche muss zum Premium-Design von aspectraOS passen.

## 2. Container- und App-Updates

Für über den aspectraOS App Store installierte Apps: - Verfügbare
Updates regelmäßig und manuell prüfen. - Neue Images herunterladen. -
Compose-Projekte kontrolliert aktualisieren und Container neu
erstellen. - Bestehende Compose-Konfiguration, Umgebungsvariablen,
Netzwerke und Mounts erhalten. - Persistente Volumes und Nutzerdaten
niemals bei einem normalen Update löschen. - Healthchecks und
Startstatus nach dem Update prüfen. - Update-Ergebnis und verwendete
Image-Digests protokollieren. - Einzelne Apps oder alle Apps
aktualisieren können.

Ermögliche außerdem das Aktualisieren manuell verwalteter
Compose-Projekte, sofern sie sicher erkannt und in die Verwaltung
aufgenommen wurden. Zeige klar an, welche Projekte aspectraOS verwalten
kann und welche nicht.

## 3. Sichere Update-Strategie

Vor einem Update: - Aktuelle Compose-Konfiguration und relevante
Metadaten sichern. - Image-Tag und möglichst Image-Digest
dokumentieren. - Prüfen, ob ausreichend Speicherplatz vorhanden ist. -
Bei kritischen Apps einen konfigurierbaren Backup-Schritt anbieten bzw.
ausführen, sofern ein unterstütztes Backup-Verfahren existiert. - Auf
inkompatible oder potenziell destruktive Änderungen hinweisen.

Während und nach dem Update: - Keine Volumes oder Nutzerdaten löschen. -
Keine pauschalen `docker system prune`- oder `down -v`-Befehle
verwenden. - Container kontrolliert ersetzen. - Healthchecks und
Erreichbarkeit prüfen. - Fehler verständlich protokollieren. - Bei
Fehlschlag nach Möglichkeit auf das vorherige Image und die vorherige
Konfiguration zurückgehen.

Wichtig: Ein Rollback des Container-Images stellt nicht automatisch
Datenbank- oder Dateidaten wieder her. Kennzeichne Rollbacks daher als
best-effort und führe sie bei potenziell inkompatiblen
Datenbankmigrationen nur mit einem passenden Backup-/Restore-Verfahren
durch. Versprich keine verlustfreie Rückkehr, wenn sie technisch nicht
gewährleistet ist.

## 4. Docker Engine und Compose aktualisieren

Zeige die installierte Version von Docker Engine und Docker Compose an.
Prüfe verfügbare stabile Updates und ermögliche eine kontrollierte
Aktualisierung über den Paketmanager der gewählten Linux-Distribution
bzw. einen dafür vorgesehenen, unterstützten Installationsweg.

Anforderungen: - Keine unkontrollierten manuellen
Binärdatei-Ersetzungen. - Vorab Hinweise zu möglichen
Dienstunterbrechungen. - Sicherstellen, dass Docker nach dem Update
aktiviert und gestartet ist. - Version nach dem Update erneut prüfen. -
Fehler und Neustartbedarf anzeigen. - Keine automatische Aktualisierung
der Docker Engine ohne ausdrückliche Aktivierung durch den
Administrator.

## 5. Automatische Updates

Biete getrennte Einstellungen für: - Automatische Update-Prüfung. -
Automatische Updates ausgewählter Apps. - Automatische Updates aller
kompatiblen Apps. - Zeitfenster für Updates. - Benachrichtigungen bei
Erfolg und Fehler. - Docker-Engine-Updates (standardmäßig manuell). -
aspectraOS-Systemupdates.

Automatische Updates müssen standardmäßig konservativ konfiguriert sein.
Kritische Systemkomponenten dürfen nicht ohne explizite Zustimmung
automatisch aktualisiert werden. Der Administrator muss Updates
jederzeit pausieren können.

## 6. Verlauf und Transparenz

Speichere einen nachvollziehbaren Update-Verlauf: - App/Komponente. -
Vorherige und neue Version bzw. Image-Digest. - Start- und Endzeit. -
Auslöser (manuell/automatisch). - Ergebnis. - Fehlerdetails und
durchgeführte Wiederherstellungsschritte.

Biete Logs zum Anzeigen und Herunterladen an. Geheimnisse wie
Passwörter, Tokens und API-Schlüssel dürfen niemals in Logs erscheinen.

## 7. Sicherheit und Berechtigungen

-   Nur authentifizierte, berechtigte Administratoren dürfen Updates
    auslösen oder konfigurieren.
-   Update-Aufträge serverseitig validieren.
-   Keine beliebigen Shell-Befehle aus dem Browser entgegennehmen.
-   Docker-Zugriff über den abgesicherten Backend-Dienst ausführen.
-   Aktionen auditieren.
-   Parallele Updates desselben Compose-Projekts verhindern.
-   Bei Server-Neustart den Status laufender Update-Aufträge konsistent
    wiederherstellen.
-   Fehlerfälle und unvollständige Updates sichtbar machen.

## 8. Abnahmekriterien

Die Funktion gilt erst als umgesetzt, wenn nachweislich getestet
wurde: 1. Ein App-Image-Update wird erkannt. 2. Eine einzelne App kann
aktualisiert werden. 3. Mehrere Apps können nacheinander aktualisiert
werden. 4. Konfiguration und persistente Volumes bleiben erhalten. 5.
Ein fehlgeschlagenes Update wird erkannt und verständlich angezeigt. 6.
Ein möglicher Rollback wird nur unter den dokumentierten Voraussetzungen
angeboten. 7. Docker Engine- und Compose-Version werden korrekt
angezeigt. 8. Update-Verlauf und Logs sind verfügbar. 9. Automatische
Updates lassen sich konfigurieren und deaktivieren. 10. Ein
Server-Neustart führt nicht zu einem unklaren oder verlorenen
Update-Status.

Implementiere diese Anforderungen vollständig in Backend, Frontend und
Systemintegration. Keine funktionslosen Update-Buttons und keine
vorgetäuschten Versionsprüfungen.
