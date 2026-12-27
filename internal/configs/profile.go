package configs

import (
	"slices"
	"strings"
)

// Profile is what makes a terminal suit a kind of equipment. Its commands only
// show something.
type Profile struct {
	Prompt   string   `json:"prompt"` // the characters a prompt ends with
	Pager    string   `json:"pager"`  // shows long output without pauses until the login ends
	Commands []string `json:"commands"`
	Marks    []Mark   `json:"marks"`
}

// Mark colours what matches, as the user's own rules do.
type Mark struct {
	Pattern string `json:"pattern"`
	Color   string `json:"color"`
	Case    bool   `json:"case"`
}

var (
	ciscoLike = []Mark{
		{`^\s*% ?(invalid|incomplete|ambiguous|unrecognized|unknown|bad|access denied|authorization)\b.*`, "red", false},
		{`%[A-Z][A-Z0-9_]*(-[A-Z][A-Z0-9_]*)*-[0-3]-[A-Z0-9_]+`, "red", true},
		{`%[A-Z][A-Z0-9_]*(-[A-Z][A-Z0-9_]*)*-4-[A-Z0-9_]+`, "yellow", true},
		{`\b(TwentyFiveGigE|TwoGigabitEthernet|FiveGigabitEthernet|FortyGigabitEthernet|FortyGigE|FourHundredGigE|AppGigabitEthernet|Bundle-Ether|Tunnel|Management|mgmt|nve|BVI|Twe|Hu|Fo|BE|Tu|Ma)\d+([/.:]\d+)*\b`, "blue", false},
	}
	huaweiLike = []Mark{
		{`^\s*(error:|% ?(unrecognized|incomplete|ambiguous|wrong|too many)).*`, "red", false},
		{`\b(XGigabitEthernet|Ten-GigabitEthernet|FortyGigE|HundredGigE|Eth-Trunk|Bridge-Aggregation|Route-Aggregation|Vlanif|Vlan-interface|LoopBack|MEth|XGE|GE|10GE|25GE|40GE|100GE)\d+(/\d+)*(\.\d+)?\b`, "blue", false},
	}
)

var profiles = map[string]Profile{
	"ios":   {"#>", "terminal length 0", []string{"show ip interface brief", "show interfaces status", "show interfaces {{interface}}", "show version", "show inventory", "show logging", "show cdp neighbors detail", "show lldp neighbors", "show vlan brief", "show spanning-tree", "show mac address-table", "show ip arp", "show ip route", "show ip ospf neighbor", "show ip bgp summary", "show running-config"}, ciscoLike},
	"iosxr": {"#", "terminal length 0", []string{"show ipv4 interface brief", "show interfaces description", "show interfaces {{interface}}", "show version", "show platform", "show logging", "show lldp neighbors", "show arp", "show route", "show ospf neighbor", "show bgp summary", "show configuration commit list", "show running-config"}, ciscoLike},
	"nxos":  {"#", "terminal length 0", []string{"show ip interface brief vrf all", "show interface status", "show interface {{interface}}", "show version", "show module", "show logging last 100", "show cdp neighbors", "show lldp neighbors", "show vlan brief", "show vpc", "show port-channel summary", "show mac address-table", "show ip arp", "show ip route", "show ip bgp summary", "show running-config"}, ciscoLike},
	"asa": {"#>", "terminal pager 0", []string{"show interface ip brief", "show nameif", "show version", "show failover", "show conn count", "show xlate count", "show access-list", "show route", "show arp", "show crypto ikev2 sa", "show vpn-sessiondb summary", "show logging", "show running-config"},
		append(slices.Clone(ciscoLike), Mark{`\bhitcnt=0\b`, "yellow", false})},
	"eos": {"#>", "terminal length 0", []string{"show ip interface brief", "show interfaces status", "show interfaces {{interface}}", "show version", "show inventory", "show logging last 1 hours", "show lldp neighbors", "show vlan", "show mlag", "show port-channel summary", "show mac address-table", "show ip arp", "show ip route", "show bgp summary", "show bgp evpn summary", "show running-config"}, ciscoLike},
	"junos": {"#>%", "set cli screen-length 0", []string{"show interfaces terse", "show interfaces descriptions", "show interfaces {{interface}}", "show version", "show chassis hardware", "show chassis alarms", "show system alarms", "show log messages | last 100", "show lldp neighbors", "show ethernet-switching table", "show arp no-resolve", "show route summary", "show ospf neighbor", "show bgp summary", "show system commit", "show configuration | display set"},
		[]Mark{
			{`^\s*(error|syntax error|unknown command|warning):?.*`, "red", false},
			{`\bEstabl\b`, "green", false},
			{`\b((ge|xe|et|gr|st|lt|vt|sp)-\d+/\d+/\d+|(ae|irb|lo|fxp|em|me|reth|fab|vme|vlan)\d*)([.:]\d+)+\b|\b(ge|xe|et)-\d+/\d+/\d+\b`, "blue", false},
		}},
	"sros": {"#", "environment no more", []string{"show port", "show router interface", "show version", "show chassis", "show card", "show log log-id 99", "show system lldp neighbor", "show router arp", "show router route-table", "show router ospf neighbor", "show router bgp summary", "show service service-using", "show system alarms"},
		[]Mark{{`^\s*(minor|major|critical|error):.*`, "red", false}, {`\blag-\d+(:\d+)?\b`, "blue", false}}},
	"vrp":     {">]", "screen-length 0 temporary", []string{"display ip interface brief", "display interface brief", "display interface {{interface}}", "display version", "display device", "display alarm active", "display logbuffer", "display lldp neighbor brief", "display vlan", "display mac-address", "display arp", "display ip routing-table", "display ospf peer brief", "display bgp peer", "display current-configuration"}, huaweiLike},
	"comware": {">]", "screen-length disable", []string{"display ip interface brief", "display interface brief", "display interface {{interface}}", "display version", "display device", "display logbuffer", "display lldp neighbor-information list", "display vlan brief", "display irf", "display link-aggregation summary", "display mac-address", "display arp", "display ip routing-table", "display ospf peer", "display bgp peer ipv4", "display current-configuration"}, huaweiLike},
	"panos": {">#", "set cli pager off", []string{"show system info", "show interface all", "show interface {{interface}}", "show high-availability state", "show session info", "show session all filter source {{address}}", "show arp all", "show routing route", "show routing protocol bgp summary", "show vpn ike-sa", "show vpn ipsec-sa", "show system resources", "show jobs all"},
		[]Mark{
			{`^\s*(unknown command|invalid syntax|server error).*`, "red", false},
			{`\b(deny|drop|reset-(client|server|both))\b`, "red", false},
			{`\ballow\b`, "green", false},
			{`\b(ethernet\d+/\d+(\.\d+)?|(tunnel|loopback|vlan)\.\d+)\b`, "blue", false},
		}},
	"aoscx": {"#>", "no page", []string{"show ip interface brief", "show interface brief", "show interface {{interface}}", "show version", "show system", "show logging -r", "show lldp neighbor-info", "show vlan", "show vsx status", "show lacp interfaces", "show mac-address-table", "show arp", "show ip route", "show running-config"},
		[]Mark{{`^\s*(invalid input|% ).*`, "red", false}, {`\b(lag ?\d+|\d{1,2}/[1-9]/\d{1,2})\b`, "blue", false}}},
	// It can only be turned off for everyone, in the configuration.
	"fortios": {"#$", "", []string{"get system status", "get system performance status", "get system interface physical", "diagnose ip address list", "get system arp", "get router info routing-table all", "get router info bgp summary", "get router info ospf neighbor", "get system ha status", "get vpn ipsec tunnel summary", "diagnose sys session stat", "show system interface {{interface}}", "show firewall policy"},
		[]Mark{
			{`^\s*(command parse error|command fail|unknown action|node_check_object fail).*`, "red", false},
			{`\b(deny|blocked|dropped)\b`, "red", false},
			{`\baccept\b`, "green", false},
			{`\b(port|wan|internal|dmz)\d+\b`, "blue", false},
		}},
	"routeros": {">", "", []string{"/interface print", "/ip address print", "/system resource print", "/system routerboard print", "/system identity print", "/log print", "/ip neighbor print", "/ip arp print", "/ip route print", "/interface bridge host print", "/interface bridge vlan print", "/ip firewall filter print stats", "/ip dhcp-server lease print", "/export terse"},
		[]Mark{
			{`^\s*(bad command name|syntax error|expected|failure:|no such item|input does not match).*`, "red", false},
			{`\b(sfp-sfpplus|sfpplus|sfp|ether|bridge|vlan|wlan|wifi|bonding|combo)\d+\b`, "blue", false},
		}},
}

// ProfileOf gives what suits a kind, or nothing for one that is not known.
func ProfileOf(id string) Profile { return profiles[id] }

// Pager is the command that shows long output without pauses, for this login
// only. "" means that there is none.
func Pager(id, prompt string) string {
	// The newer interface of SR OS has the user's name in the prompt.
	if id == "sros" && strings.Contains(prompt, "@") {
		return "environment more false"
	}
	return profiles[id].Pager
}
