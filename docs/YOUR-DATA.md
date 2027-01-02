# Your data

Where GeekTerm keeps its data, how to encrypt it, and how to have the same sessions on several computers. All of it is in the first steps when GeekTerm is new, and later under **File > Data on This Computer** and **File > Synchronise with Other Computers**. **Help > First Steps** shows the first steps again, without the choice of folder.

## Where it is

The standard folder is `~/Library/Application Support/GeekTerm` on macOS and `%AppData%\GeekTerm` on Windows. You can choose another one on a disk of this computer or on a drive you connect.

- A folder that iCloud, OneDrive, Google Drive or Dropbox carries is refused, and so is a network drive: a database that is copied while it is written to gets damaged. Use the synchronisation instead.
- A move is made when GeekTerm starts the next time. Everything is copied and compared before the new place is used. The old files stay until you delete them in the same window.
- If the drive is not connected, GeekTerm says so and waits. It does not start with empty data.

## Backup, and putting one back

**File > Back Up Database** writes everything in the database to one file. When the data is encrypted, a `.key` file with the same name is put beside it. Keep the two together, and remember the password.

**File > Put Back a Backup** replaces what you have with a backup. It is also in the first window when GeekTerm is new, and in the window that is shown when the data cannot be opened.

1. Choose the backup. GeekTerm reads all of it, and checks that it is not damaged, that it is not from a newer version, and that the key fits. Until that is done nothing is changed. The password for the data is only asked for when the keychain does not have the key. When GeekTerm has a lock, its password is asked for too.
2. Quit GeekTerm and open it again. The files change places at the start, before anything is open. If that is interrupted, it goes on at the next start.
3. What you had is kept in a folder named `earlier-data-` and the time, in the data folder. To go back, put back the file `geekterm.db` in it. Delete it under **File > Data on This Computer** when you no longer need it.

| In a backup | Not in it |
|---|---|
| Sessions, folders, login profiles, templates, proxies, scripts, commands, colours, layouts and settings | Passwords in the keychain |
| The password for the lock: after this, the one from the backup counts | The list of host keys, logs and saved output |
| Saved configurations, but they can only be opened with the keychain of the computer that read them | |

Nothing in a backup starts by itself. The schedules in it are turned off, no sessions open when GeekTerm starts, and local terminals use the standard shell, until you choose otherwise. If sessions or folders in it start a program on this computer to connect, GeekTerm says how many: look at **Proxy command** in them first if the backup is not your own. Permission to use old encryption does not come along either: GeekTerm says how many sessions had it, and you allow it again in those whose equipment cannot be upgraded. That also counts when you go back to what you had before. While a backup waits to be put back, the encryption and the synchronisation cannot be changed.

The synchronisation is off after a backup has been put back. Turn it on again when you have looked at the data. The backup then counts as a new computer: nothing is deleted on the others, what they have changed since is kept, and what was deleted since the backup comes back on all of them.

## When the data cannot be opened

If the keychain does not have the key, GeekTerm asks for the password for the data. If the database is damaged, or `geekterm.key` is missing, it shows why. In both cases you can put back a backup, choose another folder, or start again with empty data. The old data is kept in the folder, in case the password or the missing file is found.

## Encryption

Choose a password of at least 12 characters. The whole database is then encrypted, and GeekTerm opens as before: the key is in the keychain of the system. The password is only asked for on a new computer, for a copy, or when the keychain has been reset. Copies that GeekTerm made before an upgrade or a synchronisation, or when a backup was put back, are deleted if they are not encrypted.

**Keep the password in your password manager.** If both the keychain and the password are lost, nobody can open the data, and neither can a later version of GeekTerm.

If you have only forgotten the password, GeekTerm still opens on this computer, but the password cannot be changed without the old one. Turn on the synchronisation, which has a password of its own, or export the sessions, and take them to another computer while you can.

Take the file `geekterm.key` along when you copy the folder yourself. A backup made in GeekTerm gets a `.key` file beside it. It is worthless without the password.

Encryption does not cover session logs, files you export, the list of host keys, or what is on the screen. See [Security](SECURITY-ARCHITECTURE.md#data-at-rest) for what it protects against.

## Several computers

There are two ways. Both are encrypted, need no login and no server of GeekTerm's, and send the same things.

| | Directly between the computers | Through a cloud folder |
|---|---|---|
| Needs | The local network, or a VPN such as Tailscale | iCloud Drive, OneDrive, Google Drive, Dropbox or another shared folder |
| The computers | Two of them must be on at the same time. A third can carry the changes between two that never are | Need not be on at the same time |
| To connect | A code that is used once | A password |

A computer uses one of them at a time. To change, turn the synchronisation off on all computers first. Nothing is deleted by that.

### Directly between the computers

1. Open **File > Synchronise with Other Computers** on both computers, and choose **Directly between the computers**.
2. Choose **Show a code** on one and **Type a code** on the other. If one of them has a strict firewall, such as a computer from work, show the code on the other one.
3. Choose the computer that is found, and type the code. Over Tailscale or another VPN it is not found by itself: type the address that is shown below the code, or the name of the computer in Tailscale.

Everything from both is put together. A computer that was not synchronised before makes a copy of its data first. Passwords in the keychain do not come along. Add further computers in the same way, from any one that takes part. The others get to know it by themselves.

- Changes go over after a few seconds. They are also looked for every 30 seconds, so it is enough that one of two computers can reach the other. One that has not answered for a while is tried less often, up to five minutes apart, and at once when something changes here or you choose **Synchronise now**.
- GeekTerm listens on TCP port 47470, or one of the next four if it is taken, or any other if they all are. The port is shown below the code and under **Address…**. UDP port 47470 is only for being found on the local network. Both are open only while this synchronisation is on, or a code is shown. Only addresses on local networks and VPNs get an answer, so it does not work over the open internet, also not with public IPv6 addresses on two different networks. Windows may ask whether GeekTerm may be reached: allow it on private networks.
- **Address…** is for a computer that is not found by itself, for example because it got a new address in another network.
- **Remove…** shuts a computer out. Your other computers do the same when they hear of it, and until then it can still exchange changes with them. What it already has stays on it. If it was lost or stolen, remove it on each of your other computers yourself, and change the passwords and keys that it had.
- A computer whose keychain has lost the key must be turned off here and connected again.

### Through a cloud folder

GeekTerm writes one encrypted file per computer in a folder named `GeekTerm` in your iCloud Drive, OneDrive, Google Drive or Dropbox, or in another folder that your computers share. The cloud program carries the files. GeekTerm needs no login to the cloud.

1. Turn it on at the first computer: choose the folder and a password of at least 12 characters.
2. Wait until the cloud program has finished.
3. Choose the same folder on the next computer. GeekTerm sees that another computer is there, and asks for the password. What both have is put together, and a copy of the data is made first. Until the data of another computer has arrived, GeekTerm says that the cloud program has not fetched the files yet, and changes nothing.

### What goes along

| Goes along | Stays on each computer |
|---|---|
| Sessions, folders, login profiles, templates, proxies | Passwords in the keychain |
| Commands, keys, scripts, scratchpad | Host keys: each computer checks for itself |
| Colour schemes, named layouts, most settings, and the terminal settings of a session or folder | Permission for old algorithms and unencrypted connections, and proxy commands |
| | Saved configurations, NetBox, LibreNMS and lab servers, schedules, sessions that open at the start, the audit list, logs. Of the settings for all sessions: language, font, text size, size of the window's contents, screen reader, shell, log folder, updates, notices, what opens at the start, the time before password managers are locked, and the questions before pasting and closing |

Where something must be added on this computer, such as a password or a permission, the window lists it. If another computer changes the host or the protocol of a session, you must give the permission here again.

- You can turn it off and on again. What you changed or deleted in between then goes to the others. If the same thing was changed there meanwhile, that change is kept, and lists such as commands are put together.
- Through a cloud folder, changes are sent after a few seconds and fetched at least every 30 seconds, and then the cloud program takes its time.
- If the same session is changed on two computers, the later change wins, by the clocks of the computers. Different sessions do not disturb each other.
- **Turn off…** keeps everything on this computer. With a cloud folder, a tick box also deletes the files in it, which ends it for all.
- If the key for a cloud folder is gone from the keychain, turn it off and on again with the password.
- It is not a backup: what you delete is deleted on all computers.
