// English text is the key. A new language is one more dictionary.
const da: Record<string, string> = {
  // Errors from the core that the user can act on.
  "The 1Password CLI is not connected to the 1Password app. In 1Password, open Settings > Developer and turn on “Integrate with 1Password CLI”.": "1Password CLI er ikke forbundet med 1Password-appen. Åbn Indstillinger > Udvikler i 1Password, og slå integration med 1Password CLI til.",
  "connection lost": "forbindelsen blev tabt",
  "authentication cancelled": "Login blev annulleret", "the 1Password CLI (op) is not installed": "1Password CLI (op) er ikke installeret",
  "Search sessions": "Søg i sessioner", "New session": "Ny session", "New folder": "Ny mappe", "Quick connect": "Hurtig forbindelse",
  "Local terminal": "Lokal terminal", "Favorites": "Favoritter", "Recent": "Seneste", "Sessions": "Sessioner", "No matches": "Ingen resultater",
  "No sessions yet": "Ingen sessioner endnu", "Create a session or connect directly to a host.": "Opret en session, eller forbind direkte til en vært.",
  "Connect": "Forbind", "Edit…": "Rediger…", "Duplicate": "Dupliker", "Delete": "Slet", "Delete…": "Slet…", "Rename and settings…": "Navn og indstillinger…",
  "Add to favorites": "Føj til favoritter", "Remove from favorites": "Fjern fra favoritter", "New session here…": "Ny session her…", "New subfolder…": "Ny undermappe…",
  "Connect to {n} sessions": "Forbind til {n} sessioner", "Delete {n} sessions?": "Slet {n} sessioner?", "Delete the session “{name}”?": "Slet sessionen “{name}”?",
  "Delete the folder “{name}” with everything in it?": "Slet mappen “{name}” med alt indhold?", "{n} sessions will be deleted.": "{n} sessioner bliver slettet.",
  "This cannot be undone.": "Det kan ikke fortrydes.", "Cancel": "Annuller", "Save": "Gem", "Close": "Luk", "Name": "Navn", "Host": "Vært", "Port": "Port",
  "Folder": "Mappe", "(top level)": "(øverste niveau)", "User name": "Brugernavn", "Credential profile": "Loginprofil", "Jump host": "Jumphost", "Protocol": "Protokol",
  "Description": "Beskrivelse", "Tags": "Tags", "comma separated": "adskilt af komma", "Platform": "Platform", "Site": "Site", "Environment": "Miljø", "Rack": "Rack", "VRF": "VRF",
  "Inherited: {v}": "Nedarvet: {v}", "Inherited: {v} (from {o})": "Nedarvet: {v} (fra {o})", "none": "ingen", "None": "Ingen", "ask when connecting": "spørg ved forbindelse",
  "Connection": "Forbindelse", "Details": "Detaljer", "Advanced": "Avanceret", "Keepalive (seconds)": "Keepalive (sekunder)", "Connect timeout (seconds)": "Timeout ved forbindelse (sekunder)",
  "Terminal type": "Terminaltype", "Log session to file": "Log sessionen til fil", "Forward SSH agent": "Videresend SSH-agent", "On": "Til", "Off": "Fra",
  "Port forwards": "Portvideresendelser", "One per line: L port:host:port, R port:host:port or D port": "Én pr. linje: L port:vært:port, R port:vært:port eller D port",
  "Allow legacy algorithms": "Tillad forældede algoritmer", "Enables SHA-1 and other broken cryptography for this session only. Use it for equipment that cannot be upgraded.": "Slår SHA-1 og anden brudt kryptografi til, kun for denne session. Brug det til udstyr, der ikke kan opgraderes.",
  "Edit session": "Rediger session", "Edit folder": "Rediger mappe", "Sessions in this folder inherit these settings.": "Sessioner i mappen nedarver disse indstillinger.",
  "Credential profiles": "Loginprofiler", "New profile": "Ny profil", "Edit profile": "Rediger profil", "Password": "Adgangskode", "One-time code": "Engangskode", "Passphrase": "Adgangssætning",
  "Private key file": "Privat nøglefil", "Choose…": "Vælg…", "SSH agent": "SSH-agent", "System agent": "Systemets agent", "1Password agent": "1Password-agent", "Do not use an agent": "Brug ikke en agent",
  "Ask when connecting": "Spørg ved forbindelse", "From 1Password": "Fra 1Password", "In the system keychain": "I systemets nøglering", "Save in keychain": "Gem i nøglering", "Saved in the keychain": "Gemt i nøgleringen",
  "Fixed": "Fast", "Vault": "Boks", "Item": "Element", "Field": "Felt", "Loading…": "Henter…", "Select…": "Vælg…", "Change": "Skift",
  "The 1Password CLI (op) is not installed.": "1Password CLI (op) er ikke installeret.", "You can also type a reference:": "Du kan også skrive en reference:",
  "Only references are stored. The password is fetched when you connect.": "Kun referencer gemmes. Adgangskoden hentes, når du forbinder.",
  "No profiles yet": "Ingen profiler endnu", "A profile can be used by any number of sessions.": "En profil kan bruges af vilkårligt mange sessioner.",
  "Host keys": "Værtsnøgler", "Forget": "Glem", "No host keys saved": "Ingen gemte værtsnøgler", "Keys in ~/.ssh/known_hosts are also used, but are not shown or changed here.": "Nøgler i ~/.ssh/known_hosts bruges også, men vises og ændres ikke her.",
  "Settings": "Indstillinger", "Theme": "Tema", "Follow the system": "Følg systemet", "Dark": "Mørkt", "Light": "Lyst", "Language": "Sprog", "Terminal font": "Terminalskrifttype", "Font size": "Skriftstørrelse",
  "Scrollback lines": "Linjer i historik", "Copy when text is selected": "Kopiér, når tekst markeres", "Menus change language after a restart.": "Menuerne skifter sprog efter genstart.", "Data folder": "Datamappe",
  "Unknown host key": "Ukendt værtsnøgle", "You are connecting to {host} for the first time. Compare the fingerprint with one you trust.": "Du forbinder til {host} for første gang. Sammenlign fingeraftrykket med et, du stoler på.",
  "Trust and connect": "Stol på og forbind", "The host key has changed": "Værtsnøglen er ændret",
  "{host} presented a different key than last time. Someone may be intercepting the connection, or the device was replaced or reinstalled. Do not continue until you know which.": "{host} viste en anden nøgle end sidst. Nogen kan være ved at opsnappe forbindelsen, eller enheden er udskiftet eller geninstalleret. Fortsæt ikke, før du ved hvilken.",
  "Recorded": "Gemt", "Presented": "Vist nu", "Type {host} to replace the recorded key": "Skriv {host} for at erstatte den gemte nøgle", "Replace key and connect": "Erstat nøgle og forbind", "Disconnect": "Afbryd",
  "Log in to {host}": "Log ind på {host}", "Log in": "Log ind", "Connecting": "Forbinder", "Connected": "Forbundet", "Disconnected": "Afbrudt",
  "Press Enter to reconnect": "Tryk Enter for at forbinde igen", "Paste {n} lines?": "Indsæt {n} linjer?", "Each line runs as soon as it is pasted.": "Hver linje udføres, så snart den er indsat.", "Paste": "Indsæt", "Copy": "Kopiér", "Clear": "Ryd",
  "Open link?": "Åbn link?", "Open": "Åbn", "Find": "Find", "Regular expression": "Regulært udtryk", "Previous": "Forrige", "Next": "Næste", "Split right": "Del til højre", "Split down": "Del nedad",
  "Close “{name}”? The connection will be dropped.": "Luk “{name}”? Forbindelsen afbrydes.", "Close terminal": "Luk terminal", "Host, user@host or host:port": "Vært, bruger@vært eller vært:port",
  "Backup saved": "Sikkerhedskopi gemt", "Error": "Fejl", "Session": "Session", "Toggle session list": "Vis eller skjul sessionslisten",
};
let lang = "da";
export const setLanguage = (l: string) => { lang = l; document.documentElement.lang = l; };
export function t(key: string, args: Record<string, string | number> = {}): string {
  let v = (lang === "da" && da[key]) || key;
  for (const k in args) v = v.replaceAll(`{${k}}`, () => String(args[k]));
  return v;
}
