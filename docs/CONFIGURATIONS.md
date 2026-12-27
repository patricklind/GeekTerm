# Saved configurations

Open **Terminal > Configurations** or the Configs button. **Save configuration** reads the configuration of the equipment in this terminal, or in all connected ones in the window, and keeps it.

- A new version is kept only when something has changed. Otherwise the last one is marked as still the same.
- **See changes** shows what differs from the version before, under the interface or section it belongs to. **Compare…** takes any two versions, also of two devices.
- The search looks in the newest configuration of every device, for example for a VLAN or an address.
- GeekTerm never writes to the equipment. To put something back, save the version as a file or copy it, and do it yourself.

## Equipment

GeekTerm asks for the version (`show version`, and `display version` or `show system info` if that is refused) the first time, and remembers what it was. You can also choose the kind on a session or a folder, or write a command of your own there.

| Kind | Command |
|---|---|
| Cisco IOS XR | `show running-config` |
| Cisco NX-OS | `show running-config` |
| Cisco ASA | `show running-config` |
| Cisco IOS / IOS XE | `show running-config` |
| Arista EOS | `show running-config` |
| Juniper Junos | `show configuration \| no-more` |
| Nokia SR OS | `admin display-config`, else `admin show configuration \| no-more` |
| Huawei VRP | `display current-configuration` |
| HPE Comware | `display current-configuration` |
| Palo Alto PAN-OS | `show config running` |
| Aruba | `show running-config` |
| Fortinet FortiOS | `show` |
| MikroTik RouterOS | `/export terse`, else `/export` |

The commands and the texts they are recognised by come from the makers' public documentation. They have been tested with simulated answers, not with real equipment.

A configuration is not saved when the equipment refuses the command, says that it left something out, or gives something that does not start or end as a whole one. A command of your own is only checked for the first two. Log in with the rights to see all of the configuration first; on Cisco that is `enable` with level 15. The terminal must stand at a prompt for commands, so that nothing is typed as an answer to a question.

Lines that change by themselves, such as the time of the last change, are left out when versions are compared. So are messages that Cisco writes on the console.

Some changes cannot be seen: FortiOS writes the same password or private key in a new way each time, ASA shows keys as `*****`, and RouterOS 7 leaves secrets out.

## By the clock

**Terminal > Scheduled Reading…** reads configurations at the days and the time you choose, from a folder, all sessions, or the ones you pick. The list shows the next time, and what was new, unchanged or failed the last time.

- It only happens while GeekTerm is open and not locked, and the computer is awake. GeekTerm does not start itself. If the time was missed, it is done when GeekTerm is open again, unless you turn that off. Several missed times become one.
- GeekTerm makes its own connections, four at a time, and closes them again. Your open terminals are not used. A device gets at most ten minutes.
- Nobody is there to answer. The login must be saved in a credential profile, and you must have connected once and accepted the server's key. A server that is unknown, has another key, or asks for something that is not saved, fails and is listed. GeekTerm never accepts a key by itself.
- Equipment that did not answer is tried again, two times with 15 minutes between unless you choose otherwise. The result so far can be seen while it waits, and you get one message when all of it is done. An unknown server or a login that was refused is not tried again, as that could lock the account. If the next fixed time comes first, it takes over. Changing the schedule ends the new attempts.
- A password manager must be unlocked. 1Password may show its own question on the screen.
- Forwards and agent forwarding of the session are not used. A log that the session has is written.
- Local terminals and serial ports are left out, and a session that runs a command instead of a shell fails, so that the command is never run by the clock.
- When GeekTerm is locked, also by itself after a time, a reading in progress ends. What was not done is listed as failed.
- After the computer has been asleep, GeekTerm waits a minute for the network.

## Where they are kept

Configurations hold password hashes and keys, so they are compressed and encrypted (AES-256-GCM) in GeekTerm's database. The key is made on this computer and is in the system's keychain: Keychain on macOS, Credential Manager on Windows, Secret Service on Linux.

- A copy of the database on another computer cannot open them without that key. Save what you need as files.
- If the key is lost, they cannot be read, and new ones cannot be saved until the old ones are deleted. Then GeekTerm makes a new key.
- Names, addresses, times and the number of lines are not encrypted.
- A log of the session is written as always, and is not encrypted.
- They stay when a session is deleted. Delete them in the panel.
