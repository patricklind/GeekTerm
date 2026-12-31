# Saved configurations

Open **Terminal > Configurations** or the Configs button. **Fetch a copy** reads the configuration of the equipment in this terminal, or in all connected ones in the window, and keeps it.

- A new version is kept only when something has changed. Otherwise the last one is marked as still the same.
- **See changes** shows what differs from the version before, under the interface or section it belongs to. **Compare…** takes any two versions, also of two devices.
- The search looks in the newest configuration of every device, for example for a VLAN or an address.
- Reading changes nothing on the equipment. **Send configuration…** does, and only after you have seen the lines and said yes. See below.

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

## Sending a change

**Send configuration…** sends lines that you write, or take from a file, to the equipment in this terminal or in all connected ones in the window.

1. Write only the lines to change, as you would in the terminal. Empty lines and remarks are left out, and so are `configure terminal`, `end` and the like first and last, since GeekTerm sends those itself. In the middle, commands that would end the change are refused, and so are commands that save. At most 5,000 lines of up to 1,000 characters can be sent at a time.
2. GeekTerm shows all that will be sent, with its own commands in grey. Nothing has been sent yet. Lines that may cut your connection, or that remove or restart something, are marked, and you must say that you have looked at them. GeekTerm only knows some such commands, so a line without a mark is not a promise. The prompt is shown beside each terminal, so that you can see which device it is on now. Equipment that is open in two terminals gets the change once.
3. When you say yes, GeekTerm reads and saves the configuration, sends the lines one at a time, and waits for the prompt after each. Nothing is sent if the terminal already stands in the configuration, or if its prompt has changed since you saw the plan. It stops at the first line that is refused, that asks a question, or that leaves the configuration. Typing in the terminal also stops it.
4. It reads the configuration again, and **See changes** shows what became different. This is also done after a refusal, since some of the lines may be in effect. The line that was refused is shown, and **Correct and send again** opens what you wrote. It is kept in memory only, until it is sent, the results are cleared, the terminal is closed or GeekTerm locks, and for 15 minutes at most.

More than one device is taken one at a time, and the rest are left alone when it does not go well on one. They must be of the same kind.

| Kind | How | After a restart |
|---|---|---|
| Cisco IOS / IOS XE, ASA, Arista EOS, Aruba | `configure terminal` … `end` | `write memory`, if you choose it |
| Cisco NX-OS | `configure terminal` … `end` | `copy running-config startup-config`, if you choose it |
| Cisco IOS XR | `configure exclusive` … `commit`, `end` | Kept by the commit |
| Juniper Junos | `configure exclusive` … `commit`, `exit configuration-mode` | Kept by the commit |
| Nokia SR OS, classic | `/configure` … `exit all` | `admin save`, if you choose it |
| Nokia SR OS, MD-CLI | `edit-config exclusive`, `/configure` … `commit`, `quit-config` | `admin save`, if you choose it |
| Huawei VRP | `system-view` … `commit` where the equipment waits for it, `return` | Save it yourself; it asks questions |
| HPE Comware | `system-view` … `return` | `save force`, if you choose it |
| Fortinet FortiOS | The lines as they are, each `config` with its `end` | Kept at once |
| MikroTik RouterOS | `/`, then the lines | Kept at once |

- On IOS XR, Junos, Nokia with MD-CLI, and Huawei equipment that waits for a commit, the equipment takes all of the change or nothing. GeekTerm throws the change away when a line or the commit is refused. On the others each line takes effect at once, and is not taken back.
- If the equipment does not say that it saved, GeekTerm tells you so.
- An answer that starts with `%` counts as a refusal unless GeekTerm knows it as a warning, so it may stop too early.
- A change that is not kept after a restart can be a way back: if you lose the connection, a restart undoes it.
- GeekTerm sees from the prompt which command line a Nokia has, and whether a Huawei waits for a commit. If a Huawei already has changes that wait, nothing is sent, so that those of others are not used or thrown away.
- Palo Alto PAN-OS cannot be sent to. A change there is shared with other administrators, and the public documentation does not say how to throw away only one's own.
- A banner over several lines can be sent to Cisco, Arista and Aruba equipment, but not to ASA, which takes one `banner` command for each line. Write it as in the terminal: `banner motd ^C`, the text, and `^C` last. The mark may not be in the text. On Arista write `banner motd`, the text, and `EOF` on a line of its own. The text is only sent when the equipment says that it waits for one (`Enter TEXT message` or the like). If it refuses the command or says something else, GeekTerm stops there, since the text would be run as commands.
- Cisco IOS / IOS XE also accepts a certificate import written as `crypto pki import NAME certificate` followed by one complete PEM X.509 certificate. GeekTerm validates the PEM certificate before showing the plan, then sends the command. The certificate and `quit` are only sent after the equipment displays its certificate prompt. The plan marks this as importing or replacing a certificate and requires the extra risk acknowledgement. `crypto pki authenticate NAME` is refused because it can ask for a CA fingerprint that a person must check and accept. Other multiline text and commands with a question mark are not supported.
- GeekTerm must know what the equipment is: from the session, or because its configuration was saved before.
- This has been tried with simulated equipment and with FRRouting, which has commands like Cisco's. Certificate import has only been tried with a simulated Cisco prompt, not real IOS / IOS XE equipment. Try it first on something that may fail.
- A log of the session also holds what you send, and is not encrypted.
- It never happens by the clock, from a script or from an imported file. The audit log says that something was sent and to which terminal, not what.

## By the clock

**Terminal > Scheduled Reading…** reads configurations at the days and the time you choose, from a folder, all sessions, or the ones you pick. A schedule can have at most 1,000 sessions. The list shows the next time, and what was new, unchanged or failed the last time.

- It only happens while GeekTerm is open and not locked, and the computer is awake. GeekTerm does not start itself. If the time was missed, it is done when GeekTerm is open again, unless you turn that off. Several missed times become one.
- GeekTerm makes its own connections, four at a time, and closes them again. Your open terminals are not used. A device gets at most ten minutes.
- Nobody is there to answer. The login must be saved in a credential profile, and you must have connected once and accepted the server's key. A server that is unknown, has another key, or asks for something that is not saved, fails and is listed. GeekTerm never accepts a key by itself.
- Equipment that did not answer is tried again, two times with 15 minutes between unless you choose otherwise (up to five times, with 1 to 120 minutes between). The result so far can be seen while it waits, and you get one message when all of it is done. An unknown server or a login that was refused is not tried again, as that could lock the account. If the next fixed time comes first, it takes over. Changing the schedule ends the new attempts.
- A password manager must be unlocked. 1Password may show its own question on the screen.
- Forwards and agent forwarding of the session are not used. A log that the session has is written.
- Local terminals and serial ports are left out, and a session that runs a command instead of a shell fails, so that the command is never run by the clock.
- When GeekTerm is locked, also by itself after a time, a reading in progress ends. What was not done is listed as failed.
- After the computer has been asleep, GeekTerm waits a minute for the network.

## Where they are kept

Configurations hold password hashes and keys, so they are compressed and encrypted (AES-256-GCM) in GeekTerm's database. The key is made on this computer and is in the system's keychain: Keychain on macOS, Credential Manager on Windows, Secret Service on Linux.

- A copy of the database on another computer cannot open them without that key. Save what you need as files.
- If the key is lost, they cannot be read, and new ones cannot be saved until the old ones are deleted. Then GeekTerm makes a new key.
- Names, addresses, times and the number of lines are only encrypted if you [encrypt all of GeekTerm's data](YOUR-DATA.md#encryption).
- A log of the session is written as always, and is not encrypted.
- They stay when a session is deleted. Delete them in the panel.
