// The sections of Settings with their search words, shared by Settings and the quick search.
// [id, label in the quick search, search words]
export const SETTINGS = [
  ['account', 'Konto & Sicherheit', 'passwort profilbild 2fa totp passkey zwei schritte authenticator'], ['personalization', 'Personalisierung', 'hintergrund farbe akzent taskleiste dock sprache language'],
  ['users', 'Benutzer', 'konto rolle'], ['access', 'Apps & Freigaben', 'rechte sichtbar familie immich store app benutzer'], ['network', 'Netzwerk', 'ip dhcp hostname'], ['remote', 'Fernzugriff', 'vpn wireguard qr unterwegs'], ['notify', 'Benachrichtigungen', 'ntfy gotify mail push handy'], ['automations', 'Automationen', 'regeln wenn dann'], ['guests', 'Gastzugang', 'babysitter gast link besuch'], ['home', 'Zuhause', 'türklingel klingel strompreis tibber awattar personen anwesenheit'], ['board', 'Kalender & Dienste', 'ical müll abfuhr uptime erreichbarkeit google nextcloud'], ['storage', 'Speicher', 'festplatte disk smart freigabe smb nfs samba time machine netzlaufwerk docker aufräumen prune raid verbund spiegel'], ['ups', 'USV', 'stromausfall batterie nut ups'], ['history', 'Verlauf', 'auslastung cpu ram temperatur diagramm statistik'],
  ['backups', 'Sicherungen', 'backup restic snapshot wiederherstellen rollback nas smb nfs zweites ziel cloud datei'], ['system', 'System', 'neustart herunterfahren https ssl zertifikat lets encrypt version'], ['logs', 'Logs & Audit', 'protokoll'],
]

/** The groups of Settings, in this order; each section belongs to one. */
export const SETTINGS_GROUPS = [
  { id: 'me', label: 'Ich', sections: ['account', 'personalization'] },
  { id: 'household', label: 'Haushalt', sections: ['users', 'guests', 'notify'] },
  { id: 'home', label: 'Zuhause', sections: ['automations', 'board', 'home'] },
  { id: 'server', label: 'Server', sections: ['network', 'remote', 'storage', 'ups', 'backups'] },
  { id: 'system', label: 'System', sections: ['system', 'access', 'history', 'logs'] },
] as const

export const searchWords = (id: string) => SETTINGS.find(([s]) => s === id)?.[2] ?? ''
