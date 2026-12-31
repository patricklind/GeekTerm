package noc

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEveryLicensedSignatureMatchesItsDocumentedTemplate(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Signatures(); got != 109 {
		t.Fatalf("got %d signatures, want 109", got)
	}
	var records []Signature
	if err := json.Unmarshal(bundled, &records); err != nil {
		t.Fatal(err)
	}
	for _, signature := range records {
		t.Run(signature.ID, func(t *testing.T) {
			if signature.SourceLicense != "Apache-2.0" || signature.UpstreamCommit == "" {
				t.Fatalf("missing rights provenance: %+v", signature)
			}
			fixture := regexp.MustCompile(`\{[A-Za-z0-9_]+\}`).ReplaceAllString(signature.ExampleLog, "sample-value")
			for _, got := range m.Match(fixture) {
				if got.ID == signature.ID {
					return
				}
			}
			t.Fatalf("documented example did not match: %q", fixture)
		})
	}
}

func TestCommonWordsAloneAreNotFaultMatches(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"BGP", "System operational", "local", "forward", "LOGIN", "Interface is up"} {
		if got := m.Match(line); len(got) != 0 {
			t.Errorf("%q matched %+v", line, got)
		}
	}
}

func TestMatchCLIRecognizesSpecificInterfaceAndCounterPatterns(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		line string
		id   string
	}{
		{"Gi1/0/1 is err-disabled, line protocol is down", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"Physical interface: ge-0/0/0, Enabled, Physical link is Down", "GT-CLI-INTERFACE-DOWN"},
		{"2: enp0s31f6: <BROADCAST,MULTICAST> mtu 1500 state DOWN mode DEFAULT", "GT-CLI-INTERFACE-DOWN"},
		{"0 CRC, 3 input errors, 0 output errors", "GT-CLI-INTERFACE-COUNTER"},
		{"RX errors: 0 dropped: 4", "GT-CLI-INTERFACE-COUNTER"},
	}
	for _, test := range cases {
		t.Run(test.id+"/"+test.line, func(t *testing.T) {
			for _, got := range m.MatchCLI(test.line) {
				if got.ID == test.id {
					if got.Vendor != "Generic CLI" || got.SourceURL != "" {
						t.Fatalf("generic match claims a vendor source: %+v", got)
					}
					return
				}
			}
			t.Fatalf("did not find %s in %+v", test.id, m.MatchCLI(test.line))
		})
	}
}

func TestMatchCLIDoesNotReportHealthyOrZeroCounters(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Gi1/0/1 is up, line protocol is up", "0 CRC, 0 input errors, 0 output errors", "RX errors: 0 dropped: 0"} {
		for _, got := range m.MatchCLI(line) {
			if strings.HasPrefix(got.ID, "GT-CLI-") {
				t.Errorf("%q produced generic finding %+v", line, got)
			}
		}
	}
}

func TestRedactsEvidenceAndMatchesStructuredLog(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	line := "BGP-5-ADJCHANGE: peer 192.0.2.10 (VRF blue AS 64512) old state Established event Down new state Idle password=secret authorization: Bearer abc123 host=sw1 username=alice tenant=acme peer6=fe80::1"
	if got := m.Match(line); len(got) == 0 {
		t.Fatal("structured BGP event did not match")
	}
	redacted := redact(line)
	for _, sensitive := range []string{"192.0.2.10", "password=secret", "abc123", "sw1", "alice", "acme", "fe80::1"} {
		if strings.Contains(redacted, sensitive) {
			t.Fatalf("sensitive value %q remained: %q", sensitive, redacted)
		}
	}
}

func TestHostWordInDocumentedMessageIsNotRedactedAsIdentity(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	line := "orchagent Set operation status DOWN to host interface Ethernet0"
	for _, got := range m.Match(line) {
		if got.ID == "NPL-SONIC-INTERFACE_DOWN-01" {
			return
		}
	}
	t.Fatal("structured SONiC host-interface message did not match")
}

func TestSanitizeKeepsUTF8ValidWhenItTruncates(t *testing.T) {
	got := Sanitize(strings.Repeat("é", 321))
	if !utf8.ValidString(got) || len([]rune(got)) != 320 {
		t.Fatalf("invalid or incorrectly truncated excerpt: %q", got)
	}
}

// The lines are written as the equipment writes them, with its own prefix.
func TestRecognizesLogLinesAsTheEquipmentWritesThem(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ line, id string }{
		{"*Mar  1 00:04:11.123: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/1, changed state to down", "GT-CLI-INTERFACE-DOWN"},
		{"000123: Dec 31 12:00:00.123 CET: %LINEPROTO-5-UPDOWN: Line protocol on Interface GigabitEthernet1/0/1, changed state to down", "NPL-IOS-INTERFACE_DOWN-02"},
		{"Dec 31 12:00:00: %LINK-5-CHANGED: Interface Vlan10, changed state to administratively down", "NPL-IOS-INTERFACE_DOWN-01"},
		{"Dec 31 12:00:00: %OSPF-5-ADJCHG: Process 1, Nbr 192.0.2.2 on GigabitEthernet0/1 from FULL to DOWN, Neighbor Down: Dead timer expired", "NPL-IOS-OSPF_NEIGHBOR_DOWN-01"},
		{"Dec 31 12:00:00: %SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.9)", "NPL-IOS-USER_EXIT_CONFIG_MODE-01"},
		{"Dec 31 12:00:00: %PM-4-ERR_DISABLE: bpduguard error detected on Gi1/0/5, putting Gi1/0/5 in err-disable state", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"Dec 31 12:00:00: %PM-SW1-4-ERR_DISABLE: link-flap error detected on Gi1/0/5, putting Gi1/0/5 in err-disable state", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"Dec 31 12:00:00 leaf1 Ebra: %LINEPROTO-5-UPDOWN: Line protocol on Interface Ethernet1, changed state to down", "NPL-EOS-INTERFACE_DOWN-01"},
		{"RP/0/RSP0/CPU0:Dec 31 12:00:00.123 : ifmgr[234]: %PKT_INFRA-LINK-3-UPDOWN : Interface GigabitEthernet0/0/0/1, changed state to Down", "NPL-IOSXR-INTERFACE_DOWN-01"},
		{"2026 Dec 31 12:00:00 n9k %ETHPORT-5-IF_DOWN_LINK_FAILURE: Interface Ethernet1/1 is down (Link failure)", "NPL-NXOS-INTERFACE_DOWN-01"},
		{"2026 Dec 31 12:00:00 n9k %STP-2-BLOCK_BPDUGUARD: Received BPDU on port Ethernet1/7 with BPDU Guard enabled. Disabling port.", "NPL-NXOS-STP_BLOCK_BPDUGUARD-01"},
		{"Dec 31 12:00:00  mx1 mib2d[1234]: SNMP_TRAP_LINK_DOWN: ifIndex 520, ifAdminStatus up(1), ifOperStatus down(2), ifName ge-0/0/1", "NPL-JUNOS-INTERFACE_DOWN-01"},
		{"Dec 31 12:00:00  mx1 rpd[1234]: RPD_OSPF_NBRDOWN: OSPF neighbor 192.0.2.2 (realm ospf-v2 ge-0/0/0.0 area 0.0.0.0) state changed from Full to Down due to InActiveTimer (event reason: neighbor was inactive and declared dead)", "NPL-JUNOS-OSPF_NEIGHBOR_DOWN-02"},
		{"Dec 31 12:00:00  mx1 xntpd[1234]: NTP Server 192.0.2.3 is Unreachable", "NPL-JUNOS-NTP_SERVER_UNREACHABLE-01"},
		{"Dec 31 12:00:00  mx1 craftd[1234]:  Major alarm set, PEM 1 Input Failure", "NPL-JUNOS-MAJOR_ALARM_SET-01"},
		{"Dec 31 2026 12:00:00 HUAWEI %%01IFNET/4/IF_STATE(l)[3]:Interface GigabitEthernet0/0/1 has turned into DOWN state.", "NPL-HUAWEI-INTERFACE_DOWN-01"},
		{"Dec 31 12:00:00 sonic NOTICE swss#orchagent: :- updatePortOperStatus: Set operation status DOWN to host interface Ethernet0", "NPL-SONIC-INTERFACE_DOWN-01"},
	} {
		if !found(m.MatchCLI(test.line), test.id) {
			t.Errorf("%s was not found in %q: %v", test.id, test.line, ids(m.MatchCLI(test.line)))
		}
	}
}

func TestRecognizesPortsWithADescriptionAndCountersFromLinux(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ line, id string }{
		{"Gi1/0/5                      err-disabled 10           auto   auto 10/100/1000BaseTX", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"Gi1/0/5   Uplink to core     err-disabled 10           auto   auto 10/100/1000BaseTX", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"Te1/1/1   was connected 1    err-disabled trunk        full    10G SFP-10GBase-SR", "GT-CLI-INTERFACE-ERRDISABLED"},
		{"        RX errors 5  dropped 0  overruns 0  frame 5", "GT-CLI-INTERFACE-COUNTER"},
		{"        TX errors 0  dropped 0 overruns 0  carrier 7  collisions 0", "GT-CLI-INTERFACE-COUNTER"},
		{"     rx_crc_errors: 12", "GT-CLI-INTERFACE-COUNTER"},
		{"     port.rx_dropped: 3", "GT-CLI-INTERFACE-COUNTER"},
		{"     rx_queue_0_drops: 2", "GT-CLI-INTERFACE-COUNTER"},
	} {
		if !found(m.MatchCLI(test.line), test.id) {
			t.Errorf("%s was not found in %q: %v", test.id, test.line, ids(m.MatchCLI(test.line)))
		}
	}
}

func TestHealthyOutputGivesNoFault(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"Dec 31 12:00:00: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/1, changed state to up",
		"Dec 31 12:00:00: %LINEPROTO-5-UPDOWN: Line protocol on Interface GigabitEthernet1/0/1, changed state to up",
		"Dec 31 12:00:00: %PM-4-ERR_RECOVER: Attempting to recover from bpduguard err-disable state on Gi1/0/5",
		"Gi1/0/5   Uplink to core     connected    10         a-full a-1000 10/100/1000BaseTX",
		"Gi1/0/6   was err-disabled 1 connected    10         a-full a-1000 10/100/1000BaseTX",
		"The port was err-disabled 10 full days ago",
		"        RX errors 0  dropped 0  overruns 0  frame 0",
		"        TX errors 0  dropped 0 overruns 0  carrier 0  collisions 0",
		"        RX packets 81273  bytes 9812731 (9.8 MB)",
		"     rx_crc_errors: 0",
		"     rx_packets: 81273",
		"Last login: Thu Dec 31 12:00:00 2026 from 192.0.2.9",
		"login: admin",
		"aaa authentication login default local",
		"System uptime is 3 days",
	} {
		for _, got := range m.MatchCLI(line) {
			if strings.HasPrefix(got.ID, "GT-CLI-") || strings.Contains(got.ID, "_DOWN") || strings.HasPrefix(got.ID, "NPL-OPENGEAR-") {
				t.Errorf("%q gave %s", line, got.ID)
			}
		}
	}
}

func found(list []Signature, id string) bool {
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

func ids(list []Signature) (out []string) {
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}
