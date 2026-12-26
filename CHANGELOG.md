# Changelog

## 0.1.0 (unreleased)

First working version: SSH2, local shell, session manager, credential profiles (1Password, keychain, agent, key file), host key verification, jump hosts, port forwarding, tabs, split panes, session logs, Danish and English.

Found and fixed while trying the application:

- An exit status that arrived after the end of output was reported as "connection lost".
- The disconnect message was written over earlier output.
- The first field of a dialog did not get keyboard focus.
- 1Password's "no accounts configured" error now says which setting to turn on.
- The bundle is signed outside the project folder, because Finder metadata made `codesign` refuse it.
