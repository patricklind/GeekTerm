// English text is the key. A new language is one more dictionary.
const da: Record<string, string> = {
  // Errors from the core that the user can act on.
  "The 1Password CLI is not connected to the 1Password app. In 1Password, open Settings > Developer and turn on “Integrate with 1Password CLI”.": "1Password CLI er ikke forbundet med 1Password-appen. Åbn Indstillinger > Udvikler i 1Password, og slå integration med 1Password CLI til.",
  "connection lost": "forbindelsen blev tabt",
  "authentication cancelled": "Login blev annulleret", "the 1Password CLI (op) is not installed": "1Password CLI (op) er ikke installeret",
  "closed by the remote host": "lukket af den anden ende", "the server did not answer in time": "serveren svarede ikke i tide",
  "host key was not accepted": "værtsnøglen blev ikke godkendt", "no user name given": "der blev ikke angivet et brugernavn", "not found": "findes ikke",
  "name is required": "Navn skal udfyldes", "host is required": "Vært skal udfyldes", "host is too long": "Værtsnavnet er for langt", "host must not start with a dash": "Værtsnavnet må ikke begynde med en bindestreg",
  "port must be between 1 and 65535": "Porten skal være mellem 1 og 65535", "keepalive must be between 0 and 3600 seconds": "Keepalive skal være mellem 0 og 3600 sekunder",
  "connect timeout must be between 1 and 600 seconds": "Timeout ved forbindelse skal være mellem 1 og 600 sekunder", "a session cannot be its own jump host": "En session kan ikke være sin egen jumphost",
  "jump hosts form a loop": "Jumphosts peger på hinanden i en ring", "a folder cannot be moved into itself": "En mappe kan ikke flyttes ind i sig selv",
  "a field is too long or contains control characters": "Et felt er for langt eller indeholder styretegn", "the credential profile no longer exists": "Loginprofilen findes ikke længere",
  "expected op://vault/item/field": "skal være op://boks/element/felt", "1Password: the field is empty": "1Password: feltet er tomt", "the secret is empty or too long": "Adgangskoden er tom eller for lang",
  "invalid font name": "Ugyldigt skriftnavn", "font size must be between 6 and 72": "Skriftstørrelsen skal være mellem 6 og 72", "scrollback must be between 0 and 1,000,000 lines": "Historikken skal være mellem 0 og 1.000.000 linjer",
  "only http and https links can be opened": "Kun http- og https-links kan åbnes", "the backup cannot replace the database in use": "Sikkerhedskopien må ikke erstatte databasen, der er i brug",
  "the profile is used by {0} sessions or folders": "Profilen bruges af {0} sessioner eller mapper", "a jump host here is used by {0} other sessions or folders": "En jumphost her bruges af {0} andre sessioner eller mapper",
  "connect to {0}: {1}": "Forbindelse til {0}: {1}", "private key {0}: {1}": "Privat nøgle {0}: {1}", "private key: {0}": "Privat nøgle: {0}", "jump host for {0}: {1}": "Jumphost for {0}: {1}", "session: {0}": "Session: {0}",
  "system credential store: {0}": "Systemets nøglering: {0}", "start {0}: {1}": "Start af {0}: {1}", "exit status {0}": "afslutningskode {0}", "terminated by signal {0}": "stoppet af signal {0}",
  "the host key of {0} is marked as revoked": "værtsnøglen for {0} er markeret som tilbagekaldt", "invalid port forward {0} (use L port:host:port, R port:host:port or D port)": "Ugyldig portvideresendelse {0} (brug L port:vært:port, R port:vært:port eller D port)",
  "{0} offers only algorithms that are disabled as insecure; legacy algorithms can be allowed for this session: {1}": "{0} tilbyder kun algoritmer, der er slået fra som usikre. Forældede algoritmer kan tillades for sessionen: {1}",
  "Waiting for you": "Venter på dig", "Reconnect": "Forbind igen", "Reconnect “{name}”? The connection will be dropped.": "Forbind “{name}” igen? Forbindelsen afbrydes først.", "Try again": "Prøv igen",
  "Choose “Save in keychain” first.": "Vælg “Gem i nøglering” først.", "Support screen readers": "Understøt skærmlæsere", "Lets a screen reader read the terminal. Uses more power.": "Lader en skærmlæser læse terminalen. Bruger mere strøm.",
  "this protocol is not encrypted and must be allowed in the session's settings": "protokollen er ikke krypteret og skal tillades i sessionens indstillinger", "port is required for raw TCP": "Port skal udfyldes for rå TCP",
  "This connection is not encrypted": "Forbindelsen er ikke krypteret", "this connection has no break signal": "Forbindelsen har ikke noget break-signal", "a field is empty": "Et felt er tomt", "too many commands": "Der er for mange kommandoer", "too many highlighting rules": "Der er for mange regler",
  "Connecting to {0}": "Forbinder til {0}", "Forwarding {0}": "Videresender {0}",
  "Proxy": "Proxy", "Use a proxy": "Brug en proxy", "Proxy address": "Proxyadresse", "Login to the proxy": "Login til proxyen", "Ask if needed": "Spørg, hvis det er nødvendigt", "Only an https:// proxy encrypts the login.": "Kun en https://-proxy krypterer dit login.",
  "Proxy command": "Proxykommando", "A program on this computer that makes the connection. %h is the host and %p the port. It runs without a shell. Do not write passwords here.": "Et program på denne computer, der opretter forbindelsen. %h er værten og %p porten. Det køres uden shell. Skriv ikke adgangskoder her.",
  "Serial console": "Seriel konsol", "Serial port": "Seriel port", "Search again": "Søg igen", "Found: {v}": "Fundet: {v}", "No serial ports found": "Ingen serielle porte fundet", "Speed (baud)": "Hastighed (baud)", "Data bits": "Databit", "Parity": "Paritet", "Stop bits": "Stopbit",
  "No parity": "Ingen paritet", "Odd": "Ulige", "Even": "Lige", "Mark": "Mark", "Space": "Space",
  "Using proxy command {0}": "Bruger proxykommandoen {0}", "Using proxy {0}": "Bruger proxyen {0}", "The login to the proxy is not encrypted": "Login til proxyen er ikke krypteret", "proxy command: {0}": "proxykommando: {0}", "proxy {0}: {1}": "proxy {0}: {1}",
  "the proxy rejected the login": "proxyen afviste login", "the proxy wants a kind of login that is not supported": "proxyen kræver en type login, der ikke understøttes", "the proxy answered {0}": "proxyen svarede {0}", "the proxy refused the connection": "proxyen afviste forbindelsen",
  "{0} has both a jump host and a proxy; set the proxy on the first jump host": "{0} har både en jumphost og en proxy. Sæt proxyen på den første jumphost", "choose either a proxy or a proxy command": "Vælg enten en proxy eller en proxykommando",
  "a proxy address cannot contain a login; choose a credential profile instead": "En proxyadresse må ikke indeholde et login. Vælg en loginprofil i stedet", "the proxy command uses %r, but the session has no user name": "Proxykommandoen bruger %r, men sessionen har intet brugernavn", "the proxy command ends in the middle of a quote or a % code": "Proxykommandoen slutter midt i et citat eller en %-kode",
  "invalid proxy (use socks5://host:port, socks4://host:port, http://host:port or https://host:port)": "Ugyldig proxy (brug socks5://vært:port, socks4://vært:port, http://vært:port eller https://vært:port)",
  "invalid serial port (use a name such as COM3 or /dev/cu.usbserial-1)": "Ugyldig seriel port (brug et navn som COM3 eller /dev/cu.usbserial-1)", "invalid serial line settings": "Ugyldige indstillinger for den serielle linje", "serial ports: {0}": "Serielle porte: {0}", "the serial port was disconnected": "den serielle port blev afbrudt",
  "the port is used by another program": "porten bruges af et andet program", "the port was not found; is the cable connected?": "porten blev ikke fundet. Er kablet sat i?", "you do not have permission to use the port": "du har ikke adgang til porten",
  "this computer does not support these line settings": "denne computer understøtter ikke de valgte linjeindstillinger", "This session also uses a jump host. Set the proxy on the first jump host instead.": "Sessionen bruger også en jumphost. Sæt i stedet proxyen på den første jumphost.",
  "the proxy command is empty": "Proxykommandoen er tom", "the proxy command contains {0}; only %h, %p, %r and %% can be used": "Proxykommandoen indeholder {0}. Kun %h, %p, %r og %% kan bruges", "proxy command is too long": "Proxykommandoen er for lang", "proxy command contains control characters": "Proxykommandoen indeholder styretegn",
  "the user name or password is empty or too long for the proxy": "brugernavnet eller adgangskoden er tom eller for lang til proxyen", "this is not a SOCKS5 proxy": "det er ikke en SOCKS5-proxy", "this is not a SOCKS4 proxy": "det er ikke en SOCKS4-proxy", "the answer from the proxy was not understood": "proxyens svar blev ikke forstået", "SOCKS4 cannot connect to IPv6 addresses": "SOCKS4 kan ikke forbinde til IPv6-adresser",
  "general failure": "generel fejl", "the connection is not allowed": "forbindelsen er ikke tilladt", "the network is unreachable": "netværket kan ikke nås", "the host is unreachable": "værten kan ikke nås", "the connection was refused": "forbindelsen blev afvist", "the proxy cannot make connections": "proxyen kan ikke oprette forbindelser", "the address type is not supported": "adressetypen understøttes ikke", "error {0}": "fejl {0}", "the program was not found": "programmet blev ikke fundet",
  "Raw TCP": "Rå TCP", "Allow without encryption": "Tillad uden kryptering", "Everything, passwords included, can be read and changed by others on the network. Use SSH if the equipment has it.": "Alt, også adgangskoder, kan læses og ændres af andre på netværket. Brug SSH, hvis udstyret kan.", "Not encrypted": "Ikke krypteret",
  "Command line": "Kommandolinje", "Command": "Kommando", "Send": "Send", "Send to": "Send til", "This terminal": "Denne terminal", "All in this tab": "Alle i fanen", "All open terminals": "Alle åbne terminaler", "Send Break": "Send Break",
  "Send to {name}?": "Send til {name}?", "Send to {n} terminals?": "Send til {n} terminaler?", "The command may restart equipment or delete something.": "Kommandoen kan genstarte udstyr eller slette noget.", "No connected terminals": "Ingen terminaler er forbundet",
  "Nothing was sent, because a password is asked for in: {names}": "Intet blev sendt, fordi der bliver bedt om en adgangskode i: {names}", "Not every line was sent to {name}. It disconnected or asked for a password.": "Ikke alle linjer blev sendt til {name}. Forbindelsen blev afbrudt, eller der blev bedt om en adgangskode.",
  "Enter is pressed afterwards.": "Der trykkes Enter bagefter.", "Enter is not pressed afterwards.": "Der trykkes ikke Enter bagefter.", "Delete the command “{name}”?": "Slet kommandoen “{name}”?", "Saved commands": "Gemte kommandoer", "New command": "Ny kommando", "Edit command": "Rediger kommando",
  "One command per line. Do not write passwords here; they would be stored unprotected.": "Én kommando pr. linje. Skriv ikke adgangskoder her; de ville blive gemt ubeskyttet.", "Press Enter afterwards": "Tryk Enter bagefter", "Always ask first": "Spørg altid først",
  "GeekTerm also asks before common commands that restart or delete, and before sending to several terminals.": "GeekTerm spørger også før almindelige kommandoer, der genstarter eller sletter, og før der sendes til flere terminaler.", "Saved commands are shown as buttons in the command line.": "Gemte kommandoer vises som knapper i kommandolinjen.",
  "Move up": "Flyt op", "Move down": "Flyt ned", "Highlighting": "Fremhævning", "Colour words in terminals": "Farv ord i terminaler", "Rules are regular expressions. The first rule that matches decides the colour.": "Reglerne er regulære udtryk. Den første regel, der passer, bestemmer farven.",
  "Pattern": "Mønster", "Colour": "Farve", "Match case": "Forskel på store og små bogstaver", "New rule": "Ny regel", "Not a valid regular expression": "Ikke et gyldigt regulært udtryk", "Highlighting was turned off because a rule is too slow.": "Fremhævning blev slået fra, fordi en regel er for langsom.",
  "Red": "Rød", "Yellow": "Gul", "Green": "Grøn", "Cyan": "Cyan", "Blue": "Blå", "Magenta": "Magenta",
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
  "Vault": "Boks", "Item": "Element", "Field": "Felt", "Loading…": "Henter…", "Select…": "Vælg…", "Change": "Skift",
  
  "Only references are stored. The password is fetched when you connect.": "Kun referencer gemmes. Adgangskoden hentes, når du forbinder.",
  "No profiles yet": "Ingen profiler endnu", "A profile can be used by any number of sessions.": "En profil kan bruges af vilkårligt mange sessioner.",
  "Host keys": "Værtsnøgler", "Forget": "Glem", "No host keys saved": "Ingen gemte værtsnøgler", "Keys in ~/.ssh/known_hosts are also used, but are not shown or changed here.": "Nøgler i ~/.ssh/known_hosts bruges også, men vises og ændres ikke her.",
  "Settings": "Indstillinger", "Theme": "Tema", "Follow the system": "Følg systemet", "Dark": "Mørkt", "Light": "Lyst", "Language": "Sprog", "Terminal font": "Terminalskrifttype", "Font size": "Skriftstørrelse",
  "Scrollback lines": "Linjer i historik", "Copy when text is selected": "Kopiér, når tekst markeres", "Data folder": "Datamappe",
  "Unknown host key": "Ukendt værtsnøgle", "You are connecting to {host} for the first time. Compare the fingerprint with one you trust.": "Du forbinder til {host} for første gang. Sammenlign fingeraftrykket med et, du stoler på.",
  "Trust and connect": "Stol på og forbind", "The host key has changed": "Værtsnøglen er ændret",
  "{host} presented a different key than last time. Someone may be intercepting the connection, or the device was replaced or reinstalled. Do not continue until you know which.": "{host} viste en anden nøgle end sidst. Nogen kan være ved at opsnappe forbindelsen, eller enheden er udskiftet eller geninstalleret. Fortsæt ikke, før du ved hvilken.",
  "Recorded": "Gemt", "Presented": "Vist nu", "Type {host} to replace the recorded key": "Skriv {host} for at erstatte den gemte nøgle", "Replace key and connect": "Erstat nøgle og forbind", "Disconnect": "Afbryd",
  "Log in to {host}": "Log ind på {host}", "Log in": "Log ind", "Connecting": "Forbinder", "Connected": "Forbundet", "Disconnected": "Afbrudt",
  "Press Enter to reconnect": "Tryk Enter for at forbinde igen", "Paste {n} lines?": "Indsæt {n} linjer?", "Each line runs as soon as it is pasted.": "Hver linje udføres, så snart den er indsat.", "Paste": "Indsæt", "Copy": "Kopiér", "Clear": "Ryd",
  "Open link?": "Åbn link?", "Open": "Åbn", "Find": "Find", "Regular expression": "Regulært udtryk", "Previous": "Forrige", "Next": "Næste", "Split right": "Del til højre", "Split down": "Del nedad",
  "Close “{name}”? The connection will be dropped.": "Luk “{name}”? Forbindelsen afbrydes.", "Close terminal": "Luk terminal", "Host, user@host or host:port": "Vært, bruger@vært eller vært:port",
  "Backup saved": "Sikkerhedskopi gemt", "Session": "Session", "Toggle session list": "Vis eller skjul sessionslisten",
};
let lang = "da";
export const setLanguage = (l: string) => { lang = l; document.documentElement.lang = l; };
export function t(key: string, args: Record<string, string | number> = {}): string {
  let v = (lang === "da" && da[key]) || key;
  for (const k in args) v = v.replaceAll(`{${k}}`, () => String(args[k]));
  return v;
}

// Messages from the core with values in them, matched against the {0} keys above.
const patterns = Object.keys(da).filter((k) => /\{\d\}/.test(k)).map((k) => ({
  k, re: new RegExp(`^${k.replace(/[.*+?^$()|[\]\\]/g, "\\$&").replace(/\{0\}(?=.)/, "(.+?)").replace(/\{\d\}/g, "(.+)")}$`, "s"),
}));
/** Translates a message from the core, including the message it wraps. */
export function terr(text: string): string {
  if (lang !== "da" || da[text]) return t(text);
  for (const { k, re } of patterns) {
    const m = re.exec(text);
    if (m) return t(k, Object.fromEntries(m.slice(1).map((v, i) => [i, terr(v)])));
  }
  return text;
}
