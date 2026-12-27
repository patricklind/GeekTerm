#!/bin/sh
# The password is made for each run and comes from the environment.
set -e
: "${LAB_PASSWORD:?}"
if [ "$1" = small ]; then
	useradd -m -s /bin/bash lab
	echo "lab:$LAB_PASSWORD" | chpasswd
	unset LAB_PASSWORD
	echo "telnet stream tcp nowait root $(command -v telnetd) telnetd" > /etc/inetd.conf
	inetutils-inetd /etc/inetd.conf
	mkdir -p /etc/dropbear
	exec dropbear -F -E -R -p 22
fi
useradd -m -s /bin/bash lab
echo "lab:$LAB_PASSWORD" | chpasswd
unset LAB_PASSWORD
/usr/sbin/sshd -f /etc/ssh/sshd_legacy
exec /usr/sbin/sshd -D -e
