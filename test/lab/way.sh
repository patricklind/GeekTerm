#!/bin/sh
# Four computers in a row, each a network namespace: walker - r1 - r2 - goal.
# Half of what reaches goal is lost on the last piece, if the kernel can do
# that. "way.sh run <program>" runs a program on walker.
set -e
if [ "$1" = run ]; then
	shift
	LAB_WAY=$(cat /tmp/ready)
	export LAB_WAY
	exec nsenter -n -t "$(cat /tmp/walker)" "$@"
fi
for n in walker r1 r2 goal; do
	unshare -n sleep infinity &
	echo $! > "/tmp/$n"
done
sleep 1
on() {
	pid=$(cat "/tmp/$1")
	shift
	nsenter -n -t "$pid" "$@"
}
link() { # <one> <other> <number of the network>: .1 is the first, .2 the other
	ip link add "to$2" netns "$(cat "/tmp/$1")" type veth peer name "to$1" netns "$(cat "/tmp/$2")"
	on "$1" ip addr add "10.9.$3.1/24" dev "to$2"
	on "$2" ip addr add "10.9.$3.2/24" dev "to$1"
	on "$1" ip addr add "fd09:$3::1/64" dev "to$2" nodad
	on "$2" ip addr add "fd09:$3::2/64" dev "to$1" nodad
	on "$1" ip link set "to$2" up
	on "$2" ip link set "to$1" up
}
for n in walker r1 r2 goal; do
	on "$n" ip link set lo up
	# Routers that answer only now and then are met in real life, but not here.
	on "$n" sh -c 'echo 1 > /proc/sys/net/ipv4/ip_forward
		echo 1 > /proc/sys/net/ipv6/conf/all/forwarding
		echo 0 > /proc/sys/net/ipv4/icmp_ratelimit
		echo 0 > /proc/sys/net/ipv6/icmp/ratelimit
		echo "0 2147483647" > /proc/sys/net/ipv4/ping_group_range'
done
link walker r1 1
link r1 r2 2
link r2 goal 3
on walker ip route add default via 10.9.1.2
on walker ip -6 route add default via fd09:1::2
on r1 ip route add 10.9.3.0/24 via 10.9.2.2
on r1 ip -6 route add fd09:3::/64 via fd09:2::2
on r2 ip route add 10.9.1.0/24 via 10.9.2.1
on r2 ip -6 route add fd09:1::/64 via fd09:2::1
on goal ip route add default via 10.9.3.1
on goal ip -6 route add default via fd09:3::1
# The loss must not hit the questions of who has an address.
mac=$(on goal ip -o link show tor2 | sed 's/.*ether \([^ ]*\).*/\1/')
on r2 ip neigh replace 10.9.3.2 lladdr "$mac" dev togoal nud permanent
on r2 ip neigh replace fd09:3::2 lladdr "$mac" dev togoal nud permanent
kind=plain
if on r2 tc qdisc add dev togoal root netem delay 5ms loss 50%; then kind=lossy; fi
echo "$kind" > /tmp/ready
exec sleep infinity
