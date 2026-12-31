# Scripts

Open **Terminal > Scripts** or the Scripts button. Fill in what it must do, and run it in the current terminal or in all connected ones in the window. The panel shows what each run printed and how it ended.

## Without code

1. Write the commands under **Send commands**, one on each line, as you would in the terminal.
2. Choose whether to **save the answers in a file**. **Show saved files** opens the folder.
3. Choose **Run**. Without a name, the script is called after its first command.

GeekTerm waits for the answer to each command. A command that shows something (`show`, `display`, `get`) may be refused, and the rest go on. When the equipment refuses any other command, the script stops, so that the next one does not land in the wrong place.

**Add a step** has more: wait until the terminal shows a text, pause, type an answer and press Enter, press one key without Enter, and enter the saved password. If the last command of a step asks something, such as `reload` or `copy run tftp:`, let the step after it answer. GeekTerm waits up to 30 seconds for the question, types nothing if none comes, and waits for the prompt before the next command. Do not write a password in a step.

**Record what I do** makes the steps for you. **Show the code** shows what the steps are kept as. A script that does more than the steps can show, such as one with a loop, is shown as code.

## The code

Scripts are written in [Starlark](https://github.com/google/starlark-go/blob/master/doc/spec.md), a small dialect of Python: variables, lists, dictionaries, `if`, `for`, `while` and `def` work as you expect. Recursive functions are not allowed. There is no `import`, no classes, no `try`, and no f-strings; use `"%s" % x` or `"{}".format(x)`. A script cannot open files, start programs or use the network. It runs in a process of its own and is stopped if it uses more than 512 MB of memory.

## Record one

Choose **Record what I do**, do the work in the terminal, and choose **Stop recording**. The script is put in the editor for you to read, change and save.

- Lines come from the screen, so corrections and completed words come out right.
- An answer to a question for a password becomes `send_password()`. What the equipment does not repeat is not recorded, only a remark that something was typed. Passwords written *in* a command are on the screen, and are recorded; take them out.
- Commands that show something (`show`, `display`, `get`) become `print(run(...))`. Others are run with `do()`, which stands at the top of the script. It stops the script when the equipment refuses a command, so that the next one does not land in the wrong place.
- A single key is recorded as an answer to `[confirm]`, `(y/n)` and `[y/n]`. Ctrl+C, Ctrl+D and Ctrl+Z are recorded too. Other keys without Enter are not. A recording holds at most 1,000 steps.

## Functions

| Function | What it does |
|---|---|
| `run(command, timeout=60)` | Sends one line, answers page questions such as `--More--`, and gives the text up to the next prompt. Stops the script with an error if the prompt does not come back or a password is asked for |
| `send(text)` | Types a text. `\n` is Enter. Refused where a password is asked for |
| `wait(text, timeout=30, regex=False)` | Waits for a text, or one of a list of texts, and gives everything up to and with it. Gives `None` if it does not come |
| `send_password(timeout=30)` | Waits for a question for a password and answers it from the session's credential profile, or asks you. The script never sees the password |
| `find(pattern, text)` | A list of matches of a [regular expression](https://github.com/google/re2/wiki/Syntax), up to 10,000 matches and 100,000 match and capture values per call. With groups, each match is a tuple. `^` and `$` match at every line. An error is returned if the result would exceed either limit |
| `save(name, text)` | Saves a file in GeekTerm's `output` folder (**Terminal > Show Folder with Script Files**). A file is never replaced; the new one gets a number. The name keeps the ending `.txt`, `.log`, `.cfg`, `.conf`, `.csv`, `.json` or `.xml`; any other name gets `.log` after it |
| `print(...)` | Shows a text in the panel |
| `sleep(seconds)` | Waits |
| `now()` | Date and time for a file name: `2026-01-31_142500` |
| `session.name`, `session.host` | The session the script runs in |

## Examples

Save the configuration of every open device:

```python
config = run("show running-config", timeout=120)
save(session.name + "_" + now() + ".cfg", config)
```

List the ports that are down:

```python
for port, state in find(r"^(\S+)\s.*\s(up|down)\s*$", run("show ip interface brief")):
    if state == "down":
        print(session.name, port)
```

Go to privileged mode:

```python
send("enable\n")
if wait("assword:", timeout=5):
    send_password()
    wait("#")
```

## Good to know

- Typing in the terminal stops its script. So do Stop, a lost connection and quitting. Text that has not been sent yet is dropped.
- A script cannot start during the automatic login, or while a line is half typed in the terminal.
- `send` with several lines sends one at a time and waits for the equipment to answer. It stops at a question for a password.
- `send_password` answers each question once, and only a line that ends as a question does.
- More than 4 MB of output at once ends the script with an error, so nothing is missing without you knowing.
- A loop may turn about a million times in all. Pick things out of long texts with `find` rather than letter by letter.
- You are asked first when a script runs in several terminals, or holds a command that may restart equipment or delete something. The check knows common commands only, and cannot see a command that the script puts together.
- `run` finds the end of the output by the prompt. It needs a prompt that ends in `#`, `>`, `$`, `%` or `]`, or that looks the same before and after. Use `send` and `wait` for anything else.
- The largest script is 64 KB, and there can be 200 of them. A run may print 1 MB and save 16 MB in at most 1000 files.
- Scripts are stored unprotected in GeekTerm's database, unless you encrypt all of GeekTerm's data. If you synchronise with other computers, scripts are sent to them too. Do not write passwords in them.
