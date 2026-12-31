# Security architecture

## Rules

| Rule | How it is enforced |
|---|---|
| A changed host key is never accepted silently | The user must type the host address. Covered by tests |
| No secret is fetched before the host key is accepted | Secrets are resolved inside the authentication callbacks. Covered by tests |
| Legacy algorithms need permission per session | Off by default, never inherited |
| Unencrypted protocols need permission per session | Telnet and raw TCP are refused until allowed, never inherited, and marked “Not encrypted”. Stored credentials are used with them only by login steps that the user has added to that session. Covered by tests |
| Commands to several terminals are confirmed | The exact text and the terminals are shown. If one of them asks for a password, nothing is sent to any of them, and the text is not kept in the history. In a command of several lines, the rest is dropped when a password is asked for |
| Passwords are stored outside the database | Profiles hold references: `op://…` or `keychain://<id>` |
| Secrets do not reach the interface or the logs | `Secret` prints as redacted; a test checks the frames sent to the interface |
| Private keys stay in the agent | Only signing requests are sent to it |
| Remote output is never run as application code | It goes to the terminal emulator only; control characters are removed from server text shown elsewhere |
| A proxy login goes only to its own proxy | The two are inherited together, never one alone. The login is fetched when the proxy asks for it. Covered by tests |
| A proxy command belongs to one session | It is never inherited from a folder and runs without a shell. The audit log records the name of the program, not its arguments |
| A setting for all sessions cannot weaken them | The values that every session starts from leave out old algorithms, unencrypted connections, agent forwarding, forwards, proxies, jump hosts and credential profiles; those are chosen on a folder or a session as before |
| Saved configurations are encrypted | AES-256-GCM from Go's own library, with a new nonce each time and the row's id bound to it. The key is in the system's keychain, is read when it is used, and is only replaced when it is gone and nothing is left that it could open. Names, addresses and times are readable. A file the user saves is not encrypted |
| Reading a configuration changes nothing | Only commands that show something are sent, and only when the terminal stands at a prompt, so that they are not an answer to a question. A command of the user's own is never taken from an imported file |
| Sending a configuration needs a yes | The user sees every line, also those that GeekTerm adds, before anything is sent. The core works out the plan again and refuses lines it has marked unless the user agreed to them, and equipment of another kind or with another prompt than shown. It stops at the first refusal, question or key press. The text is not in the audit log or the application log |
| A recording holds no hidden text | It is made from what the equipment shows, not from the keys. The text of a password in a command is on the screen, and is recorded; the interface says so |
| A script never gets a password | `send_password()` answers only a line that asks for one, from the session's profile, and gives nothing back. Other text is refused at such a line. The question is recognised by its words, so an unusual one can be missed. Covered by tests |
| A script reaches its own terminal only | The language has no files, programs, modules or network. `save` writes new files in one folder. Steps, output and saved text are limited; typing, Stop and a lost connection end it, and what is not sent yet is dropped. Runs are written to the audit log. Memory is not limited: a script you wrote yourself can use it up |
| Texts the user writes are not a place for passwords | Scripts, the scratchpad, saved commands and texts for keys are stored unprotected in the database. The interface says so where they are written |
| An imported file cannot give permissions | Old algorithms, unencrypted connections, forwards, proxy commands, commands to run on the server, login steps, anti-idle text and agent forwarding are left out and listed. Your login profiles are used only if you tick it, and so is the login or agent forwarding of a folder that imported sessions are put in. Encrypted or plain passwords in an XML export or `.ini` files are only counted, never decrypted, and no external entity is followed. Passwords in the settings of PuTTY and KiTTY are dropped while reading. Sessions whose jump host is missing are left out instead of connecting directly. Covered by tests |
| An export holds no secrets | Login profiles are named, not included, and proxy commands and login steps stay behind. Host and user names, notes and your own fields are in it. Covered by tests |
| Nobody answers for the user | A scheduled reading fails when the server is unknown, its key has changed, or it asks for something that is not saved. No question is shown or answered, and there are no forwards and no agent forwarding. Locking ends what is running, and nothing starts while GeekTerm is locked. A command to run on the server is refused. Covered by tests, also against OpenSSH and Dropbear |
| Trust is only imported when the user has seen it | The file is shown with fingerprints first. A changed key is only replaced for the servers that are ticked, and a revoked key never becomes trusted. The new file is checked before it takes the place of the old one. Covered by tests and fuzzing |
| A saved proxy that is gone is an error | The connection is never made without it. A profile that a proxy uses cannot be deleted. Covered by tests |
| SSH agent keys stay in the agent during installation | The Public Key Assistant reads only public key data from the system or 1Password agent after the user asks to find agent keys. Before installation, GeekTerm re-reads the opaque key reference, verifies that the same fingerprint is still in that agent, and confirms that the connected account and remote address still match the dialog before sending only the public key over the already verified SSH session. Private key material is never requested or copied. Agent lookup and target-bound installation are tested against simulated SSH; the packaged dialog and real password-manager agents have not been tested end to end. |
| A chosen key is the only one | With a key chosen for a session or folder, no other key of the agent, the profile or `~/.ssh` is offered. A key in an agent stays there and is found by its fingerprint. If it is missing, GeekTerm says so. A key named in an imported file is used only if you tick it. Covered by tests, also against OpenSSH |
| NetBox and LibreNMS are only read | GeekTerm sends nothing but GET, only when you ask it to, and only to the address you wrote: it does not follow the server to another one. The address must be https, except on this computer. A certificate that the system does not trust is shown with its fingerprint before the token is sent, and another one than the accepted is always shown again. A token follows to another server only if you tick it. The token is a reference like other credentials and is fetched just before it is used. Nothing is saved before you have seen it, sessions are never deleted, and a changed address is only taken over if you tick it. The login that new sessions would offer the equipment is named before you save. Locking ends a fetch that is running. Which device a session belongs to is never taken from a file. Covered by tests |
| Labs are only read | As for NetBox, with these differences. GNS3 3, EVE-NG and Cisco Modeling Labs want a login, so the user name and password are sent to the address you wrote, and EVE-NG is logged out of afterwards; nothing else is sent than requests to read. An address without https on another computer needs your consent for that server. Consoles that use Telnet are saved only after you agree, each time, and the core refuses without it. A console address that points to this computer is refused when the lab is on another one. Covered by tests |
| Secrets in an answer from LibreNMS are not kept | A token with full rights gets the SNMP passwords of the devices in the same list. GeekTerm does not read those fields, and saves or shows nothing of them. Use a user that may only read, who does not get them. Covered by a test |
| Only a fixed command is typed by itself | Output without pauses is off until it is chosen. It sends one command from GeekTerm's own table, once, at a prompt of the equipment, never at a question, and never in scheduled reading. Covered by tests |
| A file cannot decide what a key does | Keys and output without pauses are left out of an import and listed, since they send commands. Covered by a test |
| A refused login is not repeated | A scheduled reading tries again only what never answered. Automatic reconnection needs a lost network, and stops at any failure after the host key, and always when a proxy command fails. Covered by tests |
| An automatic login gives a password only to a prompt | The steps belong to one session. A password answers only the line the cursor is on, never a banner, and is dropped if that line has changed while it was looked up. A value with a line break is refused. Typing stops the steps for good. If the connection is lost before the login is over, or within 30 seconds of a password, it is not made again by itself. Text for a password prompt is refused, so passwords are not stored in a step. Covered by tests |
| The command line takes no passwords | It opens saved sessions and SSH addresses only, with the usual host key question, and waits while a dialog is open. What a second start tells the running program is encrypted with a key in your data folder, so other programs cannot make it open something unless they can read that folder. Covered by tests, except the encryption, which is the framework's |
| Restored tabs repeat nothing | Only the choice of sessions and their place is saved. Turn it off under “At start” and it is deleted |
| Anti-idle text does not end up in a password or a command | It is held back while a line is half written, a paste is running or the last line looks like a password prompt. The prompt is recognised by its words, so an unusual one can be missed |
| A log stays in the log folder | Names are cleaned: no `..`, no slashes from a session's name, no reserved Windows names |
| The interface cannot choose local files | It gets an id for what the user chose in a system dialog or dropped on the window, never a way to name a path. Downloads go to the folder chosen in the dialog, which the panel shows |
| A server cannot write outside the chosen folder | Names are cleaned for all systems, links are left out, and the folder is opened as a root that paths cannot leave. Nothing on the computer is overwritten; a new name is used. Covered by tests with hostile names |
| Files on a server are not lost by accident | Replacing and deleting ask first (SCP cannot tell, so its dialog warns each time), and deleting does not follow links. Both, and all transfers, are written to the audit log. Covered by tests |
| A saved SFTP download resumes only against its original server | Resume records stay in the local database and contain no credentials. GeekTerm matches the session's verified host identity, confines partial paths to the chosen local folder, and checks saved samples of the partial file before offering resume. A normal shutdown saves the record; a forced kill may leave a partial without one. Changes between samples can go unnoticed. Covered by tests |
| Links and multi-line pastes are confirmed | Only `http` and `https` links open |
| Terminal text used for diagnosis stays local and is treated as untrusted | Analysis runs only after a user action, on a plain-text buffer snapshot or paste capped at 256 Ki characters. CSI and OSC escape sequences and control characters are stripped before matching; findings are rendered as text and no command is run or network request made. Covered by frontend tests |
| Nothing listens on the network | Except forwards that the user configures, and the TFTP server while the user has it on |
| Updates come only from the project | `update.json` in the newest release is signed with Ed25519: version, notes, sizes and SHA-512 of the files, so neither a file nor an old version can be passed off as new. The public key is built in; the private one is a secret that only the release workflow should reach, and it cannot be replaced in programs that are installed. Only secure addresses are followed. Nothing is asked before the user has chosen it, and the request says nothing about the computer |
| An installer that gets an administrator's rights is the signed one | Only for copies installed for all users on Windows. The installer is in the signed `update.json`. A helper locks the file against changes, compares its SHA-512 again and only then lets Windows ask for an administrator; GeekTerm itself never gets those rights. Other programs of the same user could change what the helper is told, as they could show such a question themselves |
| A bug report holds only what the user sees | Their text, the version and the operating system. Nothing is sent before the button is pressed. The window warns about addresses and passwords, and private keys are refused. There is no key to GitHub in GeekTerm: the receiver has it, can only read and make issues in one repository, limits how many, never tells why GitHub refused, and puts the text where it cannot mention people or show links. Covered by tests |
| Network tools start no shell | Ping and traceroute are started from fixed folders of the system, not through `PATH`, and get an address that GeekTerm has looked up, never the text that was written. Their output is shown as text without control characters |
| Who an address belongs to is asked only on a click | The registry gets the address and nothing about the user. It is found through IANA's lists, and only `https` is followed. Private and special addresses are never sent, and a MAC address never leaves the computer: the list of makers is fetched whole. Answers are limited in size and shown as text without control characters. Covered by tests |
| The icon says that something happened, not what | Only a number or a flash is shown outside the window, so nothing can be read while GeekTerm is locked or on a shared screen |
| A certificate is checked before anything is sent | Telnet over TLS uses TLS 1.2 or newer; 1.0, 1.1 and broken ciphers need permission for that session. A certificate that this computer trusts is accepted, any other is shown and must be accepted by you, and its key is remembered with the host keys. A key that has changed or is revoked is refused, also when the certificate is trusted. Covered by tests |
| Tools through SSH only when chosen | Ping and traceroute on a server are commands with your rights there. The host may only hold letters, digits and `.`, `-`, `_` and `:`, and may not start with `-`, so nothing else can be run. The port check and DNS lookup use the SSH connection of a terminal only when that is ticked, and only for that check. Nothing listens on this computer |
| The TFTP server is never on by itself | It must be started each time, stops when GeekTerm closes or after an hour without use, and is shown in the status line while it runs. It answers only the networks that were written, from a folder chosen in the system's dialog; a home folder or a whole disk is refused. Saving is off and is turned off again with the server. One address may have eight transfers at a time, and failed requests are recorded at a limited pace. Files are never replaced, hidden files are not given out, and paths cannot leave the folder. Covered by tests |
| Only our own half files are removed from servers | Where an upload was given up is kept in the database on this computer: the paths, size and time, and no content. It is not synchronised. The file is removed only through the same session, user and host key, and only if it is a regular file whose size and samples fit the unchanged file on this computer, or has a random name that GeekTerm made. Each removal is in the audit log. Covered by tests |
| The other end cannot start a file transfer alone | The start of a Zmodem transfer only shows a question. The user then chooses the files or the folder. A request to run a command is refused. Names are cleaned, hidden names get another one, nothing is replaced, and an unfinished file is removed. Line ends in a Zmodem upload are escaped, so a shell runs nothing if the receiver has died. Covered by tests |
| No assets from the network | Content security policy with `default-src 'none'` |

Passwords the user types for a prompt do pass from the interface to the core. Stored and provider secrets never travel the other way.

### Password managers that need unlocking

- GeekTerm runs the manager's own program and never reads its files. Secrets are not put in arguments, where other users could see them.
- Bitwarden gets the master password, and later its session key, in the environment of its own process. Programs run by the same user can read that. `bw` offers no input for this that is safer. GeekTerm keeps the session key only, not the master password.
- KeePassXC gets the password on standard input for every lookup, so GeekTerm must keep it in memory while it is open.
- What is kept is overwritten and dropped after 15 minutes without use (a setting, at most 24 hours), with **Lock and Forget Passwords**, and on quit. Copies made by Go or the web view on the way cannot be wiped.
- The question for a master password is a kind of its own, sent only by the core. A server can choose the words of a login prompt, but cannot open this dialog. A server can still write lookalike text in the terminal.
- Vault keeps its own token, normally in `~/.vault-token`. GeekTerm neither reads nor copies it.

## The lock

- It is for someone who passes by. It does not protect against a person or a program that can use your account: the database can be read, and `--forget-lock` starts GeekTerm without it when it is not running. A GeekTerm that runs does not follow that option.
- The password is stored as an Argon2id hash with a salt of its own, never as text. After three wrong ones each attempt must wait, up to a minute.
- When it locks, typed passwords are forgotten and password managers are locked. Connections, logs, transfers and scripts go on, also reconnecting by itself.
- The core keeps the state, not the window. While it is locked the core drops everything that is typed or pasted, answers to login questions and choices in the menu, whatever a window sends. What a terminal answers by itself when a program asks, such as the place of the cursor, still passes.
- Terminals cannot be moved to another window while it is locked, and the titles of the windows do not say what they show.
- The time without use follows the clock on the wall, so a computer that has been asleep is locked at the first touch.
- A setting that cannot be read leaves GeekTerm locked.

## Data at rest

The database has file mode 0600 and holds host names, user names, references and audit events. It is encrypted only if you choose it.

**Encryption of the database.** SQLite's pages go through AES-256-XTS (`vfs/xts` of `modernc.org/sqlite`), also the journal. The key is random. It is in the system's keychain, and in `geekterm.key` locked with your password: Argon2id, then AES-256-GCM, both from Go's libraries. A new password locks the same key again. Copies from before upgrades are deleted when encryption is turned on, since they are not encrypted.

- It protects a disk, a computer or a copy that gets into the wrong hands. It does not protect against programs that run as you: they can ask the keychain, or read the memory of GeekTerm.
- XTS hides the content but does not notice changes. Someone who can write to the file can damage it, or put back an older one. The size of the file and the time it was changed can be seen.
- Turning it on cannot wipe what an SSD or a backup still has of the old file. Use disk encryption as well.
- Whoever has `geekterm.key` can try passwords for as long as they like. That is why 12 characters are the least.
- Not encrypted: session logs, the list of host keys (`known_hosts`), exported files, `location.json`, and files a script or a transfer has written.

**Synchronisation.** Each computer writes one file with its records, encrypted with AES-256-GCM under a random key that is not the key of the database. The folder also has that key, locked with the password for the synchronisation in the same way. Computers that take part have it in their keychain.

- The cloud service sees the number of computers, sizes and times, but no names or addresses. Without the key it cannot change a record unnoticed, but it can delete files or put back older ones. An older file does not undo what a computer already knows to be newer.
- A record from another computer is checked like one that is typed here. It never brings permission for old algorithms or unencrypted connections, a proxy command, a host key or a password from the keychain. References to password managers go along, not what they point at.
- Whoever has the key can change your sessions and scripts on all computers. A new password does not make a new key: a computer that has been lost can still read the folder if it has access to your cloud. To shut it out, turn the synchronisation off with the files deleted, and start it again.

Session logs contain whatever the device printed. If a device echoes a password, it ends up in the log.

## Limits

- Go strings cannot be wiped, and the SSH library takes passwords as strings. Copies may stay in memory until the garbage collector reuses it.
- Software running as the same user can read process memory and may be able to use an unlocked `op` CLI or agent.
- The login to a proxy is only encrypted with an `https://` proxy. With the others the terminal says that it is not.
- A proxy command runs with your permissions, and other programs can see its arguments. Do not write passwords in it.
- Agent forwarding lets the remote administrator use your agent while you are connected. It is off by default.
- The interface runs in the operating system's web view. Its files are bundled and it may load nothing else, but its security depends on the updates of the operating system (WebView2 on Windows).
- File mode 0600 has no effect on Windows. There the database is protected by the permissions of your user folder.
- Keychain items on macOS can be read by other software you run, for example through `/usr/bin/security`.
- A typed password or passphrase is remembered only if you tick it, for that user and server or key file, after a login that worked. It stays in memory, without a time limit, until it is refused, **Lock and Forget Passwords** is chosen, or GeekTerm quits. One-time codes are never offered to be remembered.
- The interface names key files by an id. It can reach the keys in `~/.ssh` and files chosen in a dialog of the system, and never gets the private part. Passphrases for keys go from the interface to the core once, when they are typed.
- New keys are saved with access for the owner only. On Windows, Go does not set this: the file gets the permissions of its folder.
- A PuTTY key file is used only if its checksum is right and its private part belongs to its public part. How much memory and time it may ask for is limited.
- Putting a key on a server gives whoever has the key access to it. It is done only after a confirmation that names the server, sends only the public part, and is noted in the audit list.
- After a successful install (including when the public key was already present), GeekTerm stores the selected key reference on the saved SSH session that started the action. Agent keys remain stable agent references; local keys are stored by their actual path. Quick Connect has no saved session to update. The open connection does not change its login key; the choice takes effect on the next connection.
- Key files in `~/.ssh` are read into memory when they are used for login. Use an agent if keys must stay outside GeekTerm.
- A server that you accept sees the public keys that are offered to it, as with `ssh`. `IdentitiesOnly yes` in `~/.ssh/config`, or a key chosen for the session, limits it to one.
- A password is never sent, nor asked for, on a connection where you said no to a passphrase or that the server has closed. When the agent refuses to sign, you are told so and no other keys are tried in its place.
- An agent that a credential profile names is used also when `~/.ssh/config` says `IdentitiesOnly` or `PubkeyAuthentication no`, as you chose it in GeekTerm.
- `~/.ssh/config` is only read. Its commands are never run, and a path to another computer is not followed on Windows.
- `~/.ssh/known_hosts` is trusted for reading, and never written.
- No external security review has been made.
