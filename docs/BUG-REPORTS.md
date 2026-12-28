# Bug reports

**Help > Report a Bug** (also in the settings and the command palette) makes an issue in this repository.

GitHub accepts issues only from someone who is signed in. So there are two ways:

| Way | Who needs an account | When |
|---|---|---|
| Through the receiver, a small program in the folder [`relay`](../relay) | Nobody | When its address is built into GeekTerm |
| In the browser, where the form on GitHub is filled in already | Whoever reports | Always; the only way until a receiver runs |

A key to GitHub inside GeekTerm is not an option: everyone could take it out of the program and use it.

## What is sent

What the user writes, the version of GeekTerm, and the operating system with its kind of processor. No log, no host name, no terminal output, and nothing before the user presses the button. The window warns about IP addresses and what looks like a password, and a private key is refused.

## Putting the receiver up

It runs at Cloudflare Workers. You need an account there, and Node.js.

1. Make a key on GitHub: **Settings > Developer settings > Fine-grained tokens**. Choose **Only select repositories** and this one, and give it **Issues: Read and write** and nothing else. The issues will stand in the name of the account that makes the key.
2. In a terminal, in the folder `relay`:

   ```bash
   npx wrangler login
   npx wrangler deploy
   npx wrangler secret put GITHUB_TOKEN
   ```

   The last one asks for the key. Paste it there, and nowhere else: not in a file, a chat or an issue.
3. `deploy` shows an address such as `https://geekterm-reports.NAME.workers.dev`. Put it, with `/report` after it, into `Relay` in `internal/report/report.go`. It is not a secret.
4. Build GeekTerm, send a report, and close the issue again. The version that has the address must be released before users get it.

The key runs out on the day you chose. From then on the receiver answers that it cannot, and GeekTerm points to the browser. Make a new key and run the last command again.

## Limits

- Three reports a minute from one address (an IPv6 network counts as one), counted in each of Cloudflare's places.
- 20 a day from everyone together (`DAILY` in `wrangler.toml`), counted from the newest 100 issues and pull requests, so nothing is stored. Someone can use them up on purpose; then the browser is left. Reports that arrive at the same moment can go a little over.
- The same report twice within a day becomes one issue.
- The text is shown as plain text. It cannot mention people, show pictures or close other issues.
- The receiver writes no log. Cloudflare itself sees the address that a report comes from, and GitHub does not.

To stop it: `npx wrangler delete`, and delete the key on GitHub.
