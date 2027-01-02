# Changelog

## 0.18.1

### Fixes
- A tab with several terminals that is moved to another window no longer leaves an empty window behind, which also stopped saving its tabs.
- A question about a login waits while a dialog is open, so that what you type there does not end in the field for a password.
- When you come back to the wrong production equipment, the warning is shown again. Scripts, and your own keys that press Enter, ask first when the prompt has another name, as sending a command does.
- An unfinished command in `psql`, such as `sales-#`, is no longer taken for another device.
- While you search for sessions, only those that are found are connected to, changed, moved or deleted, and not the others that are selected.
- Colours and terminal settings are saved for serial and local sessions too.
- Deleting the old data after a move leaves the folder for logs alone when it is still in use.
- An iperf3 download on a slow line shows its result, also when much was on its way when the time was up.

### Known limitations
- The fixes have been tried on a Mac and with servers in containers, not by hand on Windows or with real network equipment.
- If you choose another folder for logs while a log is being written in the old one, deleting the old data after a move still removes that log.

## 0.18.0

### New features
- Keep your computers alike directly, over the local network or a VPN such as Tailscale, without a cloud and without a server. One computer shows a code and the other types it. It is under File > Synchronise with Other Computers, beside the cloud folders, and in the first steps.
- See which of your computers are connected, and remove one that you no longer have. Your other computers shut it out too.

### Fixes
- When two computers begin to be synchronised, the keys, commands and layouts of both are kept. Before, one key that both used made all other keys of the computer that joined disappear. GeekTerm now says so if something does not fit.
- A login profile that is deleted on one computer stays on another where a proxy or a server with equipment uses it, and so does its password.
- What you change or delete while the synchronisation is off is no longer undone when it was off on all computers and a new one is started, also from a cloud folder to directly between the computers.

### Known limitations
- The synchronisation directly between computers has not been tried on Windows, with a real Tailscale or with two physical computers. See [KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md).
- Removing one of four or more computers that are connected directly can part the others into two groups, if some only know each other through the one that is removed. Turn the synchronisation off on the smaller group, and connect it again with a code.
- Two computers must be on at the same time to get each other's changes directly. Every computer that takes part has the same rights.
- The new texts in other languages than Danish and English are translated by machine.

## 0.17.0

### New features
- **Production equipment**: mark a session, or a folder of sessions, as production. Its terminals get a red frame and a bar that says Production, also side by side, and a shield on the tab.
- GeekTerm warns when the prompt of production equipment shows another name than that of the session, at the start and when you go on to another device. You can say that it is the right one, and then it is remembered. The warning never stops you from typing.
- Pasting several lines and sending a command to several terminals name the production equipment in the question. When the name in the prompt is wrong, pasting and sending always ask.

### Security
- Permission to use old encryption no longer comes along when a backup is put back. GeekTerm says how many sessions had it, and you allow it again in those whose equipment cannot be upgraded.

### Fixes
- A backup with sessions that cannot be read is refused before it takes the place of your data.
- Checking unusual terminal text, such as long rows of digits, no longer stops the window for a moment or some seconds.
- What is new in a version is shown without signs such as ### and ** in the window for updates.
- The numbers of the steps from 10 in MTR are on one line.

### Known limitations
- The name is read from common kinds of prompts. With others no warning comes. With `[sw1]` on Huawei and H3C it comes at the second prompt, when `<sw1>` has not been shown first.
- If you synchronise with a computer that has GeekTerm 0.16.0 or older, changing a serial or local session there removes its mark.
- The mark for production has been tried in the Mac application and against Linux and FRRouting, but not with real equipment, a screen reader, or the application on Windows. Its texts in other languages than Danish and English are translated by machine.

## 0.16.0

### New features
- **Ping graph**, **MTR** and **iperf3** have buttons beside Local terminal. They open in a tab of their own, which can fill the whole window while it goes on measuring.
- **MTR** asks every step on the way to a device again and again, and says in plain words where packets are lost. Each step has its own graph, and the table can be copied to a spreadsheet or a mail. It shows the MPLS labels that routers tell of (not on Windows), and can show whose network each step is in (ASN), which asks Team Cymru through DNS and is off until you choose it. Under More options are the size of the packets, how many to send, the most steps, and more numbers.
- **Ping graph** draws how long a device takes to answer, for up to a day, so that you can see when a connection is slow or gone.
- **iperf3** measures the speed to and from an iperf3 server, with TCP or UDP. Nothing has to be installed on this computer. It can also go through the SSH connection of a terminal, with TCP, and GeekTerm can start iperf3 on the server for the test and stop it again.

### Improvements
- The whole window has a new look, dark and light: more air, larger buttons and rows, rounded terminals and panels, and clearer tabs.
- Files, Scratchpad, Scripts, Configs, Network and Settings are at the right edge, each with its name under the picture. The buttons for splitting are beside the tabs, and the one for a new folder is beside the search of the session list.
- An empty window has one large field: write the name of a saved session or an address, and press Enter. The marked row shows what Enter does, also in Quick connect. Your favorites and recent sessions are below it as tiles.
- Ping graph, MTR and iperf3 have everything you use on one line, and the result in large type. What you seldom change is under More options. Your favorites can be chosen with one click.
- Lost replies are marked through the whole graph, and the page says No answer at once when a device stops answering.
- New session begins with the address, and Port has its name beside it.
- Terminals side by side from the same session are numbered, and show their address when it is not the name.
- In a small window a panel lies over the terminal instead of squeezing it.
- What is on or off in Settings is shown as a switch, and the window of settings is larger.
- A favorite is not shown once more under Recent in the session list.
- “theme”, “dark” and “language” in the command palette find Settings.
- Closing a window or quitting also asks when MTR or a ping graph is running, as what was measured is gone then.

### Fixes
- Ping and traceroute on a server with Dropbear, as on many small devices, no longer end before they have begun.

### Known limitations
- The new look and the network tools have not been tried by hand on Windows or Linux, only by the automatic tests.
- MTR shows MPLS labels on Mac and Linux, but not on Windows.

## 0.15.0

### New features
- GeekTerm is also in Swedish, Norwegian, Finnish, Icelandic, Faroese, German, French, Spanish, Italian, Dutch, Polish and Portuguese (Brazil), with the menus, and all of it is in the program, so nothing is fetched. It follows the language of the computer; choose another under Settings > General. The new languages are translated by a machine, and corrections are welcome.

### Improvements
- A table for a spreadsheet has semicolons between the columns when the computer uses one of the new languages, as spreadsheets expect there.

### Fixes
- When a terminal moves to another window while a login question is open, a late answer from the window it left is no longer taken for the answer.

## 0.14.0

### New features
- **File > Put Back a Backup** puts a backup in the place of the data, also in the first window and when the data cannot be opened. What you had is kept. Nothing in a backup starts by itself: schedules are turned off, no sessions open at the start, and GeekTerm says if sessions in it start a program on this computer.
- Sessions can be exported as a table for a spreadsheet, and imported again. Cells that a spreadsheet would run as a formula are made text, and own fields that sound like a password are left out.
- Files: **Send only the new ones** when some of the files are on the server already, a name filter, a choice of order, tick boxes for permissions, and **Show in folder** when a transfer is done.
- Sessions: **Save a password…** without making a credential profile first, **Move to folder…**, and port forwards as fields instead of a syntax.
- **I use a screen reader** in the first steps and in the command palette.
- Settings > Functions turns off what you do not use: saved commands, scripts, configurations, scheduled reading, files, a file through the terminal, the TFTP server, network tools, Diagnose, inventory and the scratchpad. What is off is gone from menus, toolbar, command palette and keys, and does not run in the background. Nothing you have saved is deleted, and everything is on until you choose otherwise. The choice is for this computer only.
- Scripts can be made without code: write the commands, one on each line, and choose whether the answers are saved in a file. There are steps for waiting, answering a question, pressing a key and entering the saved password; GeekTerm waits for the question before it answers. The code is still there for those who want it, and scripts you already have work as before; the simple ones, and recordings, are shown as steps too.
- Diagnose checks what the terminal shows, or only what is marked, with one button. The same fault on many ports is told of once, counters say which interface they are from, and native VLAN, duplex, MAC flapping, OSPF and BGP messages from Cisco equipment are recognised.

### Improvements
- When a connection or a login fails, GeekTerm says in plain words what is wrong and what to do, also for keys, jump hosts, proxies, certificates, serial ports and files.
- A closed terminal can be given another name or address before it connects again, and a saved password that is missing in the keychain is asked for instead of ending the login.
- What a server writes in a login question is marked as coming from the server.
- Network tools take addresses, ports and lists as people write them, and give the result in words. **Owner** also takes a name.
- The command palette and the settings are found by everyday words, such as “backup” or “password”.
- Highlighting: a rule can be plain text, the rules that come with GeekTerm say what they find, and **Keep always** saves a text that was highlighted for the moment.
- The command line keeps the text until it is sent, and Escape goes back to the terminal.
- A proxy is written as a kind, an address and a port. The export and the import say what comes along.
- The interface can be used in a small window and at 200% size, all buttons can be reached with Tab on macOS, and lists keep their place after Edit and Delete.
- The menus and the file windows of macOS follow the language of GeekTerm.
- **Forget Typed Passwords** is the new name of Lock and Forget Passwords. A bug report can be copied and sent without an account on GitHub.
- **Duplicate** opens a copy that is not saved until you choose Save.
- Configurations: when the equipment refuses a line, the line is shown, and **Correct and send again** opens what you wrote. Versions from the same minute show their seconds.
- Scripts and Configurations tell why a button cannot be used, and a script without a name is called after its first command.
- Network tools offer the way through SSH only for a terminal that has an SSH connection.

### Fixes
- Files: Delete, Rename and Permissions in the file panel always act on the folder where they were chosen. The panel says above the list when a folder has more entries than it shows.
- Files: an upload goes to the folder that was shown when Upload was chosen, and one that waits for a silent server can be cancelled.
- SFTP: an upload of a file that becomes shorter or changes while it is sent is reported as failed, and no longer replaces the file on the server.
- SFTP: a download goes on with the other files when one is shorter than the server said, and names those that failed.
- GeekTerm quits in a few seconds when the network has gone silent and the file panel was used, and a partial download is kept if the connection is lost just as it goes on.
- Login: the time limit and Cancel also end a login when the SSH agent does not answer, or when a jump host stops answering before the terminal is open.
- Login: “Remember until GeekTerm quits” also works for the login to a proxy.
- Login: a server that has a host certificate beside its key can be used; its plain key is checked as usual.
- Login: a question follows its terminal to another window.
- A password typed in a credential profile is removed from the keychain again if you cancel the profile.
- Backup: a backup of an encrypted database never replaces another key, and is not reported as done without its own.
- Synchronisation: a damaged file of this computer is made again from its own data, and the damaged one is kept. If GeekTerm cannot tell whether the file is still being fetched, it asks in the synchronisation window.
- Synchronisation: after an old backup is put back, GeekTerm waits for its own file instead of writing an older one over it. Turning it off and on leaves no unused files.
- Synchronisation: a time in the future no longer wins over a change that has not been sent, and the window tells when the clocks of two computers are not alike.
- Synchronisation: a login profile that is deleted on another computer is kept, with its password, if something here uses it.
- Import: a CSV file that is not UTF-8 is read as Windows-1252, and the preview shows the names to check. One that is mostly UTF-8 is refused.
- A scheduled reading at midnight also runs on the day when summer time removes midnight.
- NOC Diagnose recognises log lines as the equipment writes them, ports with a description and more error counters from Linux, and no longer mistakes an optical threshold for the measurement.
- Context menus, tooltips and the command palette show the keys you have chosen yourself.
- The buttons for a file through the terminal can be reached with Cmd+F6 or Ctrl+F6.
- Messages are passed to screen readers while a dialog is open, with the reason a connection was lost, and explanations below fields are read as descriptions.
- A costly pattern in Find no longer makes the window wait.
- Telnet: when the terminal shows what is typed, the answer of a quick server is no longer shown before the line it answers. A script that waited for a question for a password could then miss it and stop. Ctrl+C no longer holds up what is typed after it while the output is paused.
- Telnet: a password that you type is not shown or logged when the server leaves it to the terminal to show what is sent. With such a server a paste is sent line by line, as each line is answered, so a long one takes longer.
- Host keys: when another terminal has saved a key for the same server while you were asked, GeekTerm asks again. Names in `known_hosts` are recognised in capital and small letters alike.
- Bitwarden and KeePassXC stay locked when GeekTerm is locked while they are being opened.
- Files that are downloaded or received can only be read by you, and so can the folders that are made for them. On Windows they follow the folder they are in.
- SFTP: a folder whose list does not end is given up, instead of filling the memory.
- Diagnose: a window title in the text no longer hides the lines after it, and long lines take no time.
- Quick Connect: a password in the address is refused also when its colon is written as `%3A`.

## 0.13.1

### Fixes
- Telnet: a password that GeekTerm sends for you is never shown in the terminal, the log or the output of a script, also when the server leaves it to the terminal to show what is sent.
- When a terminal connects again, a question from the connection before is removed, and an answer can only reach the question it was given to.
- SFTP: a download that ends before the whole file has come is reported as failed, and not as done. A file that grows meanwhile, or a server that sends less at a time than it is asked for, no longer leaves a hole in the file.
- Synchronisation: a computer that joins waits until the data of another computer has arrived, and its own commands, keys, scratchpad and settings no longer replace newer ones that arrive later.
- Synchronisation: what you change and delete while it is turned off is kept when you turn it on again.
- Synchronisation: keeping the terminal settings of a session that an older version has saved no longer undoes a later change, and a terminal setting that you clear stays cleared.
- Synchronisation: when an older version of GeekTerm changes a session or folder, a computer that was behind no longer brings back a terminal setting that was changed or cleared elsewhere, and the session keeps its folder. A session that cannot be used on this computer is tried again after an update.
- Telnet: text and file transfers are no longer damaged when the server throws output away. The byte after its mark was lost.
- SFTP: the files of a folder are downloaded in the order of their names.
- Scripts: a script that uses too much memory is stopped with the right message, also when it ends on a busy computer before the limit was noticed.
- SFTP: a transfer that a lost connection stopped is offered to another open terminal at the same place at once, also when the transfer noticed the loss first.

## 0.13.0

### New features
- Terminal presentation and interaction preferences can now be overridden per folder and session, with field-level reset to inherited settings. Resolution remains session → folder → global preferences and saved settings remain in the existing SQLite JSON column.
- After a public key is installed or found on the verified server, GeekTerm saves its stable agent reference or actual local key path on the saved SSH session that started the action. Other sessions are unchanged; Quick Connect has no saved session to update.

### Improvements
- New session, New folder and a session made from a template start in the folder that is in use in the session list.
- An address such as `admin@sw1:2222` or `ssh -p 2222 admin@sw1` in the host field of a session is divided into host, port and user name.
- Search puts whole words and whole addresses first: `sw1` finds `core-sw1` before `acc-sw10`, and `10.0.0.1` comes before `10.0.0.10`. The results show their folder.
- Typing in the session list searches it. A folder shows how many sessions there are in it and in the folders below it.
- The command palette starts with open terminals and the sessions used last, leaves out commands that need a terminal when none is open, and waits for the sessions when Enter is pressed early.
- Shortcuts are shown in the command palette, the context menus and the tooltips of the toolbar.
- A + button beside the tabs opens a connection. Find in terminal shows which match is marked, and how many there are, and is in the context menu.
- Questions about a login and a host key name the terminal they are for.
- The session editor keeps its size when the page is changed, and its pages are named for screen readers. The panel buttons keep their labels in a window of the normal size.
- Duplicate opens the copy, so its name and address can be changed.

### Fixes
- Public Key Assistant now checks that the session id supplied by the interface belongs to the active terminal before installing a key, and reports when server installation succeeded but saving the session choice failed.
- Public Key Assistant does not choose the key for a session that was changed to another server or user while the terminal was open, and says so when it could not check whether the key was added.
- Session saves retain unrecognized settings fields, and synchronization carries terminal overrides forward when an older client saves the same session or folder. Updating GeekTerm on a second computer neither removes them nor counts as a change of every session.
- Settings that are never accepted from other computers or imported files, such as a proxy command, are also refused when their names are written with other capital letters.
- A setting from a newer version among the defaults for all sessions no longer makes GeekTerm ignore the other defaults.
- The close button, the middle mouse button and Delete on a split tab close the whole tab, after a question when a terminal is connected. They closed one terminal of it.
- An address with a password in it, such as `admin:secret@sw1`, is refused in Quick connect, as it is on the command line. The password became a part of the user name, which is shown and saved.
- Enter in an empty search field no longer connects to a session that is not shown as chosen.
- SFTP: every byte of a partial download is checked before it goes on, not 32 samples, and a download can go on after GeekTerm was killed. A file is named `.part` until it is whole, so a beginning is never taken for the file.
- Files through the terminal: a sender that sends much more than the size it gave is stopped, and receiving stops before the disk is full.
- Scripts run in a process of their own and are stopped at 512 MB of memory, without affecting the terminals.
- `~/.ssh/config`: `Match` with `host`, `originalhost`, `user` and `localuser` is followed, at login and in the import. The configuration of the system is read at login.
- The import of `known_hosts` recognises scrambled names of servers that you have a saved session for.
- A key that runs a script follows when the script gets another name.
- Windows: a new key file is made for you, the system and administrators only, and a proxy command is stopped together with the programs that it started.
- Windows: closing a connection through a proxy command can no longer make GeekTerm hang.
- An unused picture is no longer part of the program.

### Known limitations
- A download that was killed before it was first noted, or one of more than 5,000 files, starts over after GeekTerm was killed.
- The new Windows parts were tested on GitHub's computers, not by hand, and nothing was tested on real equipment.

### Tests
- Scripts in a real terminal, against OpenSSH in Docker, with one that uses too much memory.
- Make the local DNS test server reserve a port usable by both TCP and UDP on Windows runners.

## 0.12.0

### New features
- The Public Key Assistant can install public keys from the system or 1Password SSH agent over an already connected, host-verified SSH session. The private key remains in the agent.

## 0.11.1

### Fixes
- Validate certificate host names and validity during custom TLS trust checks, and reject unsafe integer and port conversions.
- Tighten Quick Connect host parsing and bound PuTTY Argon2 parameters before key derivation.
- Keep legacy PPK v2 reading support; its file format requires SHA-1.

### Known limitations
- The v0.11.0 GitHub release was published without installer assets. This release provides the complete installer and update downloads.
- Some static CodeQL findings remain for custom TLS verification and format-required PPK v2 SHA-1; they require documented review.

## 0.11.0

- Live CLI pattern recognition now applies backspace to complete UTF-8 characters, preserving corrected terminal text for signature matching.
- Network tools > Diagnose includes a local, searchable catalogue of 500 context-specific network fault scenarios. It ranks text matches with visible reasons, treats severity as advisory, and keeps commands as references that are never run. The catalogue contains original GeekTerm guidance with links to public vendor CLI references; see [its provenance and license](data/noc/README.md).
- Network tools > Diagnose can explicitly enable per-terminal CLI pattern recognition. It inspects only incoming completed lines, checks 109 licensed parser signatures against both their message tag and documented message shape, and recognizes specific generic interface-state and non-zero counter patterns. It redacts the displayed excerpt, offers source-linked read-only checks for sourced parser matches, and marks generic matches as vendor and release unverified. It is off by default, keeps at most one incomplete 4 KiB line for 30 seconds, sends no commands, and clears findings when disabled or the panel closes.
- Interrupted SFTP downloads can resume after a normal quit and restart, on the same verified server identity. Resume metadata stays in the local database; uploads and SCP transfers do not resume after restart.
- Offline network diagnosis recognizes common Cisco-like, Junos physical-link and Linux `ip link` interface states, along with explicit RX/TX error and drop counters. It runs only on captured local text, caps analyzed input at 256 Ki characters, and does not issue commands.
- The Windows update test now builds a genuine PE for each advertised architecture and checks its machine type before signing the test release; the ARM64 update binary is cross-built but is not run by the x64 hosted test.
- Starlark scripts can no longer define recursive functions, and GeekTerm no longer raises the Go process stack ceiling to 2 GB. Scripts still do not have a hard per-run memory cap.
- Script `find()` calls now stop with an error before returning more than 10,000 matches or 100,000 match and capture values.
- Windows Credential Manager rejects credential values over 2,560 bytes with a clear message before calling the operating system. Other operating systems keep their own keychain limits.
- The subnet tool can allocate variable-length IPv4 and IPv6 subnets from requested host counts. IPv4 allocations account for network and broadcast addresses, including `/31` links and `/32` host routes.
- Configuration sending can import a validated PEM X.509 certificate with Cisco IOS / IOS XE `crypto pki import`, after an explicit risk acknowledgement. Fingerprint-based certificate authentication remains manual.

## 0.10.0

- GeekTerm can update itself on Windows also when it is installed for all users, with the installer or with an `.msi` file. It fetches the same kind of installer, checks that GeekTerm has signed it, closes, and Windows asks for an administrator. If you say no, the version that you have opens again. This works from 0.10.0 on, so 0.10.0 itself must be installed by hand on those computers.

## 0.9.0

- The settings are easier to find your way in: clearer groups, a picture for each page, and updates on a page of their own. A setting that you have changed has a small arrow that puts the standard value back. The window opens on the page where you left it.
- The settings suit the computer you use. They name the things of macOS, Windows or Linux, such as Finder or File Explorer, and offer only the fonts that are installed.
- Choose the shell of local terminals under Settings > Terminal: on Windows PowerShell 7, Windows PowerShell, Command Prompt, WSL or Git Bash, and on macOS and Linux those that are installed.
- Open the folders with logs and data in the file manager, straight from the settings.
- On a Mac, Settings and Check for Updates are in the GeekTerm menu, as in other programs.
- The subnet calculator has a button, a list of masks, and a list of the ways a network can be divided. It no longer shows an error while you are still writing.
- Settings > Updates tells when a copy cannot update itself, and why. On Windows that is one that is installed for all users or with an `.msi` file.
- After an update on Windows the old program is removed from the folder, and the list of installed programs shows the right version.
- Now and then a local terminal could not be opened on a Mac. GeekTerm now tries again.

## 0.8.1

- An upload that lost its connection and is given up leaves no half file on the server. It is removed when you clear the transfer or quit GeekTerm, and if there is no connection then, the next time you open the file panel in the same session. GeekTerm first compares the file with yours, and leaves it if it is not the part that was sent.

## 0.8.0

- Several files at a time with SCP, for equipment without SFTP. Write the names of the files to fetch, one on each line, or choose several to send to a folder such as `flash:`. They go one after the other, each has its own line in the list, and one that fails does not stop the others.
- Transfers that wait for each other now run in the order they were started, also with SFTP. Until now the order was left to chance.

## 0.7.0

- Consoles from GNS3, EVE-NG and Cisco Modeling Labs as sessions, under File > Get Equipment from Servers and Labs. GeekTerm shows the nodes of your labs, saves those you tick in a folder for each lab, and finds the new port when you fetch again. It changes nothing in the lab. GNS3 was tried with real servers of version 2.2 and 3.0; EVE-NG and Cisco Modeling Labs only with imitated ones, so please report what does not work.
- The consoles of GNS3 and EVE-NG use Telnet, which has no encryption. GeekTerm asks before it saves them. The same goes for a lab server that has no https.

## 0.6.0

- See who an IP address, an AS number or a MAC address belongs to, under Terminal > Network Tools > Owner. Public addresses are looked up at the internet registry that has them, when you press the button. Private and other special addresses are explained without asking anybody.
- For MAC addresses GeekTerm shows the maker, from the public list of IEEE. The list is fetched when you ask for it, and the lookup then stays on this computer. Addresses that routers share, such as VRRP and HSRP, and random ones are recognised without it.
- The icon of GeekTerm shows when something happened while you worked in another program: a connection that ended or waits for you, or a script, transfer or scheduled reading that is done. On a Mac the icon gets a number, on Windows and Linux the button on the taskbar flashes. What happened is not written there. It can be turned off under Settings > Terminal.
- Messages in GeekTerm wait for you, instead of disappearing while you are in another program.
- Quick Connect understands a pasted command such as `ssh -p 2222 admin@switch`. Before, it became a part of the user name.

## 0.5.0

- First steps when GeekTerm is new: where the data is, encryption, several computers, language and colours, and a way to your first session. All of it can be skipped, and Help > First Steps shows it again.
- Choose the folder for your data, under File > Data on This Computer. Everything is copied and compared before the new place is used, and the old files stay until you delete them. Folders of a cloud program and network drives are refused, as they damage a database.
- Encrypt your data with a password. GeekTerm opens as before; the password is for a new computer, a copy or a lost keychain. Keep it safe: without it and the keychain nobody can open the data.
- The same sessions on several computers, through your own iCloud Drive, OneDrive, Google Drive or another shared folder. What is put there is encrypted with a password that you choose. Passwords in the keychain, host keys and permissions for weak encryption stay on each computer. File > Synchronise with Other Computers ([guide](docs/YOUR-DATA.md)).
- Report a bug from GeekTerm: Help > Report a Bug. You see what is sent, and are warned about addresses and passwords. It opens GitHub with the report filled in. Sending without an account is built, and comes when its receiver runs.
- Import sessions from another terminal program that exports its settings as XML, or that keeps each session in an `.ini` file. Folders, addresses, ports, user names, descriptions, serial lines, key files and jump hosts come along. Passwords do not. File > Import Sessions now asks where the sessions are.
- Move a terminal or a whole tab to another window, or to one of its own, without losing the connection. Drag it out of the window, right-click its tab, or use Terminal > Move and Arrange > Window of Its Own. What is on the screen, the history and a running program come along.
- The title of a window says what it shows, also in the menu for choosing a window.
- Quick Connect offers your saved sessions while you type, and those used last before you do. Choose one with the arrow keys.
- A fixed number of columns for a session or a folder, such as 80 or 132. If the pane is narrower, it scrolls sideways and follows the cursor. Equipment that asks to may switch between 80 and 132 by itself.
- A file that is replaced over SFTP keeps its old content until all of the new one has arrived, so a lost connection leaves no half file. It keeps its rights and owner. Where the server cannot do this, the file is written directly as before.
- A password that is too long for the password store of the computer gives a clear message.

## 0.4.1

- Your SSH keys are tried before a password is asked for, also when they are in 1Password or another agent that only `~/.ssh/config` names. `IdentityAgent`, `IdentityFile`, `IdentitiesOnly` and `PubkeyAuthentication` are followed. Before, a program opened from the Finder saw only the empty agent of macOS.
- With many keys in the agent, more of them are tried: when a server hangs up after some, GeekTerm connects again with the next ones.
- A key in `~/.ssh` with a passphrase is no longer passed over. The passphrase is asked for when the server has accepted the key. Cancel, and you can use a password.
- Before you type a password, the terminal says what came of the keys.
- A livelier interface. Tabs, the session list and the status bar show the same state, and a terminal that lost its connection keeps a mark until you look. A lost connection shows when it is tried again, with Connect Now and Stop. Short movements show what appeared; they are off when the system asks for less motion.
- The start page has your favourites, recent sessions and layouts.
- Drag tabs, terminals and sessions to where you want them, and they snap in place: beside another terminal, along a whole side of the window, in place of another, or in a tab of their own. You see the place before you let go, and Escape cancels. Nothing is disconnected or typed by a move, and the last one can be undone.
- Terminals that share a tab have a title with their name and state. Double-click it to show one alone. Terminal > Move and Arrange has the same without dragging, and puts them in a grid, side by side or on top of each other. Every command can have a key of its own.
- The panel for files, scripts and tools can be on the left or the right. Drag its title.
- What finishes while its panel is closed is told, with a button that shows it.
- In a narrow window the session list gives way to an open panel, and can be shown on top of the terminal.
- Transfers show speed and time left, and ping shows whether the host answers now.
- Telnet over TLS, for equipment and gateways that offer it, on port 992 unless you choose another. An unknown certificate is shown before anything is sent, and one that has changed stops the connection. Old TLS versions need your permission for each session.
- Ping and traceroute can run on the server of a terminal, so that you can see what it reaches. Tick it under Terminal > Network Tools.
- A change can be sent to Nokia SR OS, with the classic or the newer (MD-CLI) command line, and to Huawei equipment that waits for a commit. If a line is refused there, the change is thrown away.
- Banners over several lines can be sent to Cisco, Arista and Aruba equipment.

## 0.4.0

- Packages for computers that an IT department manages: `.pkg` for Mac and `.msi` for Windows, Intel/AMD and ARM. They install for everybody and do not update themselves.
- The port check and DNS lookup can go through the SSH connection of a terminal, so that you can see what a server behind a jump host reaches. Tick it under Terminal > Network Tools. Ping and traceroute still work from this computer, as SSH carries only TCP.
- Flow control on serial lines: RTS/CTS or XON/XOFF. XON/XOFF is off while a file is transferred.
- Character sets for equipment that does not write UTF-8, for a session or a folder: Latin, DOS, Windows, Cyrillic, Greek, Chinese, Japanese and Korean. The status bar shows which one is used.
- Send a change to equipment, under Terminal > Configurations. You see every line first, with those that may cut the connection marked, and nothing is sent before you say yes. GeekTerm stops at the first line that is refused, and shows what became different. Several devices are taken one at a time.
- Import of the sessions of PuTTY and KiTTY, under File > Import from PuTTY, or from a file of the Windows registry editor under File > Import Sessions. Addresses, ports, users, keys, proxies, jump hosts, serial settings with flow control, and character sets come along. Passwords are never read, and what needs your permission is left out and listed.
- Imported sessions can go in a folder that you have, or at the top. Folders with the same name are joined. The login of your folder is not given to the hosts in the file unless you tick it.
- Session templates. Right-click a session and choose Save as Template, and choose the template when you make a new session. They are under File > Templates.

## 0.3.0

- GeekTerm can update itself. It asks first whether it may look for new versions. Then it looks once a day, or you do it under File > Check for Updates. A new version is only used when it is signed with the key of the project, and GeekTerm restarts only when you say so. If the new one cannot be put in place, the old one opens again and says so.
- Network tools beside the terminal, under Terminal > Network Tools: ping, also until you stop it and with packets that may not be divided, traceroute, a check of TCP ports, DNS lookup with a server of your choice, and a subnet calculator for IPv4 and IPv6. The host of the terminal is filled in.
- Equipment profiles. When you say what a session or folder is, such as Cisco IOS, Junos or FortiOS, it gets ready commands in the command line and the command palette, and colours for its log messages, errors and interfaces. GeekTerm can also turn off the pauses in long output by itself, if you choose it. 13 kinds are known.
- Sessions from LibreNMS, the same way as from NetBox: File > Get Equipment from NetBox or LibreNMS. It is only read.
- Keys of their own for a session or a folder. A key can send a text, choose something in the menu, run one of your scripts, or do as usual where the folder has changed it.
- A transfer goes on from where it was, also when the lost connection was seen while GeekTerm was sending.
- [TODO.md](TODO.md) lists everything that is missing.
- An SSH key of its own for a session or a folder: a file, or one key in the SSH agent or in 1Password's. Only that key is offered, so a server does not hang up after too many.
- A scheduled reading tries again by itself when equipment does not answer, as often and with as long between as you choose. A login that was refused is never repeated.
- Sessions from NetBox, under File > Get Equipment from NetBox: GeekTerm fetches the list, shows what is new and what has another address, and saves what you tick, in a folder for each site or role. It only reads, and only when you ask it to.
- Sessions that open and connect by themselves each time GeekTerm starts, in the order you choose, besides the tabs that come back. Choose them with a right click on a session, or under Settings > General.
- Files with Kermit, in both directions, for equipment that has nothing newer, and a slower kind for lines that only carry seven bits.
- The language follows the computer: Danish or English, whichever comes first in its list, and otherwise English. A language that was chosen before is kept.
- Configurations of network equipment can be read by the clock, under Terminal > Scheduled Reading: choose the days, a time, and a folder or some sessions. It runs while GeekTerm is open and not locked. GeekTerm connects by itself, only reads, never answers a question, and tells what changed and what failed.
- Proxies with a name, under File > Proxies. One can be used by any number of sessions and folders, and is changed in one place.
- Host keys can be imported from a `known_hosts` file and exported to one. You see each server and its fingerprint first. A key that differs from the one you have is only replaced if you tick that server, and a revoked key never comes back.
- Fixed: sending a file with Xmodem could end the shell on the server. `rz` sometimes leaves before its last answer arrives, and GeekTerm then sent the end of the file again, which a shell takes as a log out. It now says that the end was not confirmed.
- SFTP transfers go on after a lost connection. The panel shows how far a transfer came, and **Go on** continues it when you are connected again, also in a new terminal to the same server. GeekTerm checks first that the file is still the same, and otherwise starts it over.
- A lock with a password of its own, under **File > Lock GeekTerm**. It hides all windows at once, by itself after a time without use, and when GeekTerm starts. Terminals stay connected.
- Your own colours for terminals, with a preview. They can be imported from iTerm2, Windows Terminal, kitty, Ghostty and X resources, and exported.
- Files through the terminal itself: Zmodem, Ymodem, Xmodem-1K and Xmodem in both directions, and a file as text or as it is. For equipment on a serial line, and servers that SFTP cannot reach. When `sz` or `rz` is started on a server, GeekTerm notices it and asks.
- A TFTP server for firmware and configurations, under Terminal. It is off until you start it, shares one folder, answers only the networks you write, and stops by itself after an hour without use.
- Login works when the SSH agent holds many keys. Servers hang up after a few, before the password; GeekTerm now tries again without them and says so.
- Colours for one session or a folder, so that it is easy to see which equipment you are on.
- Folders for saved commands. Commands in the same folder share one button.
- Saved configurations of network equipment, in a panel next to the terminal: read them from one terminal or all, keep a version each time something has changed, see what differs between two, and search the newest of every device. They are encrypted, with the key in the system's keychain. See [docs/CONFIGURATIONS.md](docs/CONFIGURATIONS.md).
- Record a script: do the work once in the terminal, and get a script that does the same. Passwords that the equipment does not show are not recorded.
- A new settings window: eight pages, a search, a preview of colours and sizes before you save, and a way back to the standard values. New settings for colours in the terminal (nine schemes), size of everything, line height, spacing, cursor, bold, contrast, bell, mouse, scrolling, links, questions before pasting and closing, reconnecting, how long passwords are kept, the log folder, and values that every session starts from.
- Easier to use: a new session can be saved and connected in one step, a credential profile can be made from there, and a page with settings of its own has a dot. A closed terminal has buttons to connect or edit the session. An empty window offers recent sessions, or to import. Files, scratchpad and scripts share one panel whose width can be changed.
- Messages about a connection that fails say what to look at, for example that the port may be wrong or the name is not in DNS.
- Changes in a dialog are not thrown away without a question, and neither are credential profiles and host keys.
- Tabs have a menu, and a button lists all open terminals. Several messages can be seen at once, and errors stay until they are closed.
- For keyboard and screen reader: lines between panels can be moved with the arrow keys, Cmd+F6 or Ctrl+F6 goes to the next area, several sessions can be chosen with Shift and the arrows, and connections that open and close are read aloud. States are told apart by shape as well as colour.
- Scripts, in a panel next to the terminal: send commands, wait for answers, turn pages, pick out what matters and save it, in one terminal or all of them. They look like Python, cannot reach files, programs or the network, and never see a password. Typing in the terminal stops them. See [docs/SCRIPTING.md](docs/SCRIPTING.md).
- Layouts, under View: save the tabs and panes of a window under a name, and open them again together, connected or waiting for Enter. Nothing that was typed is kept or repeated.
- A list of the open terminals, under View, with a filter and a choice of several to connect, disconnect or close at once.
- Keys, under Terminal: make a key send a text or choose something in the menu.
- A scratchpad next to the terminal. The selected text or the current line can be pasted in the terminal, with the usual question about several lines. It is stored unprotected, so it is not for passwords.
- A command palette: find anything in the menus, saved commands, open terminals and sessions by typing. Cmd+Shift+P, or Ctrl+Shift+A on Windows and Linux.
- Saved commands with variables: `{{vlan}}` asks for a value each time, and `{{session}}` and `{{host}}` are filled in for each terminal.
- A key with several lines of text stops at a question for a password, so the next line is not sent as the password.
- Copy with colours, and highlight a selected text, from the right-click menu.
- Disconnect without closing the terminal.
- SSH keys, under File > SSH Keys: make a key, save a copy with another passphrase, convert a PuTTY key (.ppk), add a key to the SSH agent, and put the public key on the server a terminal is connected to. Files are never replaced.
- PuTTY keys can be used directly in a credential profile.
- Login with OpenSSH certificates, beside the key or at a path of their own, also when the key is in an agent. An expired one is reported and not used.
- A typed password or passphrase can be remembered until GeekTerm quits. It is kept in memory only, and forgotten if the server refuses it.
- Passwords, user names and one-time codes from Bitwarden, KeePassXC and HashiCorp Vault, through their own command line programs. If Bitwarden or a KeePassXC database is locked, GeekTerm asks once for all terminals, and locks again after 15 minutes without use, from the File menu, or when it quits.
- Automatic login: wait for a text and answer it with a user name, a password, a one-time code or your own text. Works over SSH, Telnet, raw TCP and serial lines. Passwords come from a credential profile when they are asked for, and are never written in the step.
- SCP for equipment without SFTP: one file by its name, in both directions.
- Open sessions and addresses from the command line, also in a running GeekTerm. See `GeekTerm --help`.
- Files over SFTP in a panel next to the terminal: look around, download, upload, new folder, rename, permissions and delete, with progress and cancel. Files and folders can be dropped on the panel. It uses the connection that is already open, so there is no second login.
- Logs: your own file names with fields such as `{name}` and `{date}`, a new file every day, text before each line and at the start and end, and start, stop and pause from the menu. Logs are also finished properly when the application quits.
- Slow pastes for equipment that loses characters: a pause after each line or character, or wait for the prompt. Esc or Ctrl+C stops one.
- Anti-idle: text sent when nothing has been typed for a while.
- A command instead of a shell on an SSH server.
- Change several sessions at once, and connect to all sessions in a folder.
- Paste with the right or middle mouse button, and Option as Meta on macOS, if you turn it on.
- Import from OpenSSH, from a table (CSV) and from GeekTerm's own files, with a preview that lists what does not come along. Imported sessions get a folder of their own, and never bring along permissions such as old algorithms, unencrypted connections, port forwards or programs to run.
- Export of all sessions or a folder, without passwords, references or proxy commands.
- Tabs, panes and windows come back at the next start, waiting for Enter, or connected if you choose that. Nothing that was typed is kept or repeated.
- A connection that is lost because of the network is made again by itself, with longer and longer pauses. A refused login is never repeated.
- Sessions with the same name that start at the same moment each get their own log.
- Connections through a proxy: SOCKS5, SOCKS4, HTTP and HTTPS, set on a folder or a session, with a login from a credential profile or asked for when the proxy wants one.
- A proxy command for a single session. It runs without a shell and is never inherited.
- Serial console with speed, data bits, parity, stop bits and break.
- The packages carry the licences of the libraries they contain.
- Known vulnerabilities are looked for in every build and once a week, and a release has a list of its components (SBOM, CycloneDX).

## 0.1.0

First working version: SSH2, local shell, session manager, credential profiles (1Password, keychain, agent, key file), host key verification, jump hosts, port forwarding, tabs, split panes, session logs, Danish and English.

Also:

- Telnet (terminal type, window size, break) and raw TCP, directly or through jump hosts. Both are off until allowed for each session.
- Highlighting of words, addresses and interfaces with your own regular expressions.
- A command line with history that sends to one terminal, a tab or all, and saved commands as buttons.

Security review:

- A revoked host key wins over a trusted one, and patterns are never written to the list of known hosts.
- A user name stored by reference is fetched only after the host key is accepted.
- RSA signatures with SHA-1 are never used.
- Database backups are readable by the owner only, and cannot replace the live database.
- Replaced and deleted keychain passwords are removed from the keychain.
- Questions from a terminal in the background wait until you open it.
- Hidden characters in pasted text are shown before you confirm.

- Cancelling and time limits also work when a jump host has stopped answering.
- A device that stops reading no longer blocks its own output.
- Highlighting rules run apart from the window, so a slow one is stopped instead of freezing it.
- Nothing is sent to several terminals while one of them asks for a password.

Found and fixed while trying the application:

- Closing a window or quitting with live terminals asks first.
- A menu choice while another application was in front opened a new window instead of acting on the one that was there.
- Closing a terminal ends its shell and closes its forwarded connections.
- Login has a time limit, and an unresponsive server is noticed.

- An exit status that arrived after the end of output was reported as "connection lost".
- The disconnect message was written over earlier output.
- The first field of a dialog did not get keyboard focus.
- 1Password's "no accounts configured" error now says which setting to turn on.
- The application in the disk image carries a signature that passes a strict check.
- The bundle is signed outside the project folder, because Finder metadata made `codesign` refuse it.
