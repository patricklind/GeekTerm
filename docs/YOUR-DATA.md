# Your data

Where GeekTerm keeps its data, how to encrypt it, and how to have the same sessions on several computers. All of it is in the first steps when GeekTerm is new, and later under **File > Data on This Computer** and **File > Synchronise with Other Computers**. **Help > First Steps** shows the first steps again, without the choice of folder.

## Where it is

The standard folder is `~/Library/Application Support/GeekTerm` on macOS and `%AppData%\GeekTerm` on Windows. You can choose another one on a disk of this computer or on a drive you connect.

- A folder that iCloud, OneDrive, Google Drive or Dropbox carries is refused, and so is a network drive: a database that is copied while it is written to gets damaged. Use the synchronisation instead.
- A move is made when GeekTerm starts the next time. Everything is copied and compared before the new place is used. The old files stay until you delete them in the same window.
- If the drive is not connected, GeekTerm says so and waits. It does not start with empty data.

## Encryption

Choose a password of at least 12 characters. The whole database is then encrypted, and GeekTerm opens as before: the key is in the keychain of the system. The password is only asked for on a new computer, for a copy, or when the keychain has been reset. Copies that GeekTerm made before an upgrade or a synchronisation are deleted, as they are not encrypted.

**Keep the password in your password manager.** If both the keychain and the password are lost, nobody can open the data, and neither can a later version of GeekTerm.

Take the file `geekterm.key` along when you copy the folder yourself. A backup made in GeekTerm gets a `.key` file beside it. It is worthless without the password.

Encryption does not cover session logs, files you export, the list of host keys, or what is on the screen. See [Security](SECURITY-ARCHITECTURE.md#data-at-rest) for what it protects against.

## Several computers

GeekTerm writes one encrypted file per computer in a folder named `GeekTerm` in your iCloud Drive, OneDrive, Google Drive or Dropbox, or in another folder that your computers share. The cloud program carries the files. GeekTerm needs no login to the cloud and has no server.

1. Turn it on at the first computer: choose the folder and a password of at least 12 characters.
2. Wait until the cloud program has finished.
3. Choose the same folder on the next computer. GeekTerm sees that another computer is there, and asks for the password. What both have is put together, and a copy of the data is made first. Until the data of another computer has arrived, GeekTerm says that the cloud program has not fetched the files yet, and changes nothing.

| Goes along | Stays on each computer |
|---|---|
| Sessions, folders, login profiles, templates, proxies | Passwords in the keychain |
| Commands, keys, scripts, scratchpad | Host keys: each computer checks for itself |
| Colour schemes, named layouts, most settings, and the terminal settings of a session or folder | Permission for old algorithms and unencrypted connections, and proxy commands |
| | Saved configurations, NetBox, LibreNMS and lab servers, schedules, sessions that open at the start, the audit list, logs. Of the settings for all sessions: language, font, text size, size of the window's contents, screen reader, shell, log folder, updates, notices, what opens at the start, the time before password managers are locked, and the questions before pasting and closing |

Where something must be added on this computer, such as a password or a permission, the window lists it. If another computer changes the host or the protocol of a session, you must give the permission here again.

- You can turn it off and on again. What you changed or deleted in between then goes to the others. If the same thing was changed there meanwhile, that change is kept, and lists such as commands are put together.
- Changes are sent after a few seconds and fetched at least every 30 seconds, and then the cloud program takes its time.
- If the same session is changed on two computers, the later change wins, by the clocks of the computers. Different sessions do not disturb each other.
- **Turn off…** keeps everything on this computer. A tick box also deletes the files in the folder, which ends it for all.
- If the key is gone from the keychain, turn it off and on again with the password.
- It is not a backup: what you delete is deleted on all computers.
