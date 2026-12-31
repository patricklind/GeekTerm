# Made from steps. It is shown as steps again as long as only they are changed.
answers = []

def show(command):
    answer = run(command)
    print("> " + command + "\n" + answer)
    answers.append("> " + command + "\n" + answer + "\n")
    return answer

def do(command):
    if find("(?i)^\\s*(%+ ?(invalid|incomplete|ambiguous|unrecognized|unknown|bad|error|command)|error:|minor:|invalid|syntax error|bad command|unknown command|command fail|command parse error|.{0,20}unrecognized command)", show(command)):
        fail("refused: " + command)

def ask(command):
    print("> " + command)
    answers.append("> " + command + "\n")
    send(command + "\n")

def said(text):
    text = text.strip()
    print(text)
    answers.append(text + "\n")

def expect(text, seconds):
    got = wait(text, timeout=seconds)
    if got == None:
        fail("did not come: " + text)
    said(got)

def question():
    got = wait(r"\n[^\n]*[?:)\]] ?$", timeout=30, regex=True)
    if got == None:
        fail("the equipment asked no question")
    said(got)

def ready():
    got = wait(r"\n[^\n]*[#>$] ?$", timeout=60, regex=True)
    if got != None:
        said(got)

ask("enable")
send_password()
ready()
show("show version")
do("configure terminal")
do("interface Gi1/0/1")
do(" description \"Uplink\" \\ æ")
do("end")
ask("copy run tftp:")
question()
send("10.0.0.9\n")
question()
send("\n")
sleep(0)
ask("reload")
expect("[confirm]", 5)
send("n")
ready()
show("show clock")
save(session.name + "_" + now() + ".txt", "\n".join(answers))
