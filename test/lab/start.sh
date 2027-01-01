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
	openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=lab -keyout /tmp/lab.key -out /tmp/lab.crt 2>/dev/null
	printf 'foreground = no\npid =\nsetuid = nobody\nsetgid = nogroup\n[telnets]\naccept = 992\nconnect = 127.0.0.1:23\ncert = /tmp/lab.crt\nkey = /tmp/lab.key\n' > /etc/stunnel/lab.conf
	stunnel4 /etc/stunnel/lab.conf
	mkdir -p /etc/dropbear
	exec dropbear -F -E -R -p 22
fi
useradd -m -s /bin/bash lab
echo "lab:$LAB_PASSWORD" | chpasswd
unset LAB_PASSWORD
iperf3 -s -D
/usr/sbin/sshd -f /etc/ssh/sshd_legacy
exec /usr/sbin/sshd -D -e
