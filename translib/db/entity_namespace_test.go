package db

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Azure/sonic-mgmt-common/internal/mdb"
)

func withEntityNamespaceFile(t *testing.T, contents string, writeEmpty bool) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "entity_namespace.json")
	switch {
	case writeEmpty:
		if err := os.WriteFile(path, []byte{}, 0644); err != nil {
			t.Fatalf("write empty config: %v", err)
		}
	case contents != "":
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatalf("write config: %v", err)
		}
	default:
		path = filepath.Join(dir, "missing_entity_namespace.json")
	}
	prev := getEntityNamespaceConfig()
	loadEntityNamespaceConfig(path)
	t.Cleanup(func() {
		setEntityNamespaceConfig(prev)
	})
}

func withMultiAsicNamespaces(t *testing.T) {
	t.Helper()
	savedNumAsic := NumAsic
	savedMap := multiDbsConfigMap
	savedSep := GlobalKeySeperator
	t.Cleanup(func() {
		NumAsic = savedNumAsic
		multiDbsConfigMap = savedMap
		GlobalKeySeperator = savedSep
	})
	NumAsic = 4
	GlobalKeySeperator = mdb.DefaultKeySeparator
	multiDbsConfigMap = map[string]map[string]interface{}{
		"asic0": {},
		"asic1": {},
		"asic2": {},
		"asic3": {},
		"host":  {},
	}
}

func TestEntityNamespace_missIsHost(t *testing.T) {
	withMultiAsicNamespaces(t)

	type row struct {
		name     string
		contents string
		empty    bool
		entity   string
	}
	cases := []row{
		{name: "no_file", entity: "AMPLIFIER-1-1-1"},
		{name: "no_file_attenuator", entity: "ATTENUATOR-1-2-1"},
		{name: "malformed", contents: `{"names": "not-an-object"}`, entity: "AMPLIFIER-1-1-1"},
		{name: "empty_file", empty: true, entity: "AMPLIFIER-1-1-1"},
		{name: "empty_object_no_match", contents: `{}`, entity: "AMPLIFIER-1-1-1"},
		{name: "no_matching_name_or_rule", contents: `{"names":{"OTHER":"asic0"},"rules":[{"match":"^ZZ(\\d+)","slot_group":1,"slot_offset":0}]}`, entity: "AMPLIFIER-1-1-1"},
		{name: "unknown_namespace_exact", contents: `{"names":{"AMPLIFIER-1-1-1":"asic99"}}`, entity: "AMPLIFIER-1-1-1"},
		{name: "unknown_namespace_rule", contents: `{"rules":[{"match":"^AMPLIFIER-\\d+-(\\d+)-","namespace":"not-a-db"}]}`, entity: "AMPLIFIER-1-1-1"},
		{name: "slot_group_non_numeric", contents: `{"rules":[{"match":"^AMPLIFIER-(\\D+)-","slot_group":1,"slot_offset":0}]}`, entity: "AMPLIFIER-x-1"},
		{name: "slot_group_out_of_range", contents: `{"rules":[{"match":"^AMPLIFIER-\\d+-(\\d+)-","slot_group":1,"slot_offset":0}]}`, entity: "AMPLIFIER-1-99-1"},
		{name: "compact_without_rule", entity: "OA0-0"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withEntityNamespaceFile(t, tc.contents, tc.empty)
			if got := GetMDBNameFromEntity(tc.entity); got != mdb.HostNamespace {
				t.Fatalf("GetMDBNameFromEntity(%q)=%q want host", tc.entity, got)
			}
		})
	}
}

func TestEntityNamespace_exactName(t *testing.T) {
	withMultiAsicNamespaces(t)
	withEntityNamespaceFile(t, `{
  "names": {
    "AMPLIFIER-1-1-1": "asic0",
    "ATTENUATOR-1-2-1": "asic1"
  }
}`, false)

	if got := GetMDBNameFromEntity("AMPLIFIER-1-1-1"); got != "asic0" {
		t.Fatalf("exact AMPLIFIER-1-1-1: got %q want asic0", got)
	}
	if got := GetMDBNameFromEntity("ATTENUATOR-1-2-1"); got != "asic1" {
		t.Fatalf("exact ATTENUATOR-1-2-1: got %q want asic1", got)
	}
}

func TestEntityNamespace_regexSlotRule(t *testing.T) {
	withMultiAsicNamespaces(t)
	withEntityNamespaceFile(t, `{
  "rules": [
    {"match": "^AMPLIFIER-\\d+-(\\d+)-", "slot_group": 1, "slot_offset": 0},
    {"match": "^ATTENUATOR-\\d+-(\\d+)-", "slot_group": 1, "slot_offset": 0},
    {"match": "^OSC-\\d+-(\\d+)-", "namespace": "asic0"}
  ]
}`, false)

	// AMPLIFIER-1-1-1 → capture slot 1 → asic0
	if got := GetMDBNameFromEntity("AMPLIFIER-1-1-1"); got != "asic0" {
		t.Fatalf("regex slot AMPLIFIER-1-1-1: got %q want asic0", got)
	}
	if got := GetMDBNameFromEntity("ATTENUATOR-1-2-1"); got != "asic1" {
		t.Fatalf("regex slot ATTENUATOR-1-2-1: got %q want asic1", got)
	}
	if got := GetMDBNameFromEntity("OSC-1-2-1"); got != "asic0" {
		t.Fatalf("regex namespace: got %q want asic0", got)
	}
	// Unmatched name → host (no built-in 3-part parser).
	if got := GetMDBNameFromEntity("APS-1-2-1"); got != "host" {
		t.Fatalf("unmatched APS-1-2-1: got %q want host", got)
	}
}

// findSampleEntityNamespaceFile locates tools/test/entity_namespace.json. The
// test binary is built and run from build/tests/translib, so a plain relative
// path does not work; try the source location, $TOPDIR, then the package dir.
func findSampleEntityNamespaceFile(t *testing.T) string {
	t.Helper()
	const rel = "tools/test/entity_namespace.json"
	var candidates []string
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates,
			filepath.Join(filepath.Dir(thisFile), "..", "..", filepath.FromSlash(rel)))
	}
	if top := os.Getenv("TOPDIR"); top != "" {
		candidates = append(candidates, filepath.Join(top, filepath.FromSlash(rel)))
	}
	candidates = append(candidates, filepath.Join("..", "..", filepath.FromSlash(rel)))
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	t.Fatalf("cannot find %s; tried %v", rel, candidates)
	return ""
}

// TestEntityNamespace_sampleFile loads tools/test/entity_namespace.json, the
// same rule set shipped for the 4-asic otn-kvm platform, and checks the key
// forms used by each transformer. Entities without a matching rule must stay
// on host (chassis-level platform and system keys).
func TestEntityNamespace_sampleFile(t *testing.T) {
	withMultiAsicNamespaces(t)

	path := findSampleEntityNamespaceFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	withEntityNamespaceFile(t, string(data), false)

	cases := []struct {
		table  string
		entity string
		want   string
	}{
		// Amplifier / attenuator (existing rules).
		{"OTN_OA", "OA0-0", "asic0"},
		{"OTN_OA", "OA1-0", "asic1"},
		{"OTN_ATTENUATOR", "VOA0-1", "asic0"},
		{"OTN_ATTENUATOR", "VOA1-1", "asic1"},
		{"OTN_OA", "AMPLIFIER-1-1-1", "asic0"},
		{"OTN_ATTENUATOR", "ATTENUATOR-1-2-1", "asic1"},
		// Channel monitor, APS, OTDR, transport line, transceiver: slot is the second number.
		{"OTN_OCM", "OCM-1-1-1", "asic0"},
		{"OTN_OCM", "OCM-1-2-1", "asic1"},
		{"APS", "APS-1-1-1", "asic0"},
		{"APS", "APS-1-2-1", "asic1"},
		{"OTDR", "OTDR-1-2-1", "asic1"},
		{"OC_COMPONENT", "PORT-1-2-L1IN", "asic1"},
		{"TRANSCEIVER", "TRANSCEIVER-1-2-C2", "asic1"},
		{"OTN_OSC", "OSC-1-1-2", "asic0"},
		{"OTN_OSC", "OSC-1-2-2", "asic1"},
		{"OTN_OSC", "OSC-1-4-2", "asic3"},
		{"OCH", "OCH-1-1-1", "asic0"},
		{"OCH", "OCH-1-2-1", "asic1"},
		// Terminal device and wavelength router: slot = value / 100.
		{"LOGICAL_CHANNEL", "CH121", "asic0"},
		{"LOGICAL_CHANNEL", "CH221", "asic1"},
		{"ETHERNET", "CH221", "asic1"},
		{"OTN", "CH221", "asic1"},
		{"OTN", "MODE221", "asic1"},
		{"OTN_WSS", "WSS0-0", "asic0"},
		{"OTN_WSS", "WSS1-0", "asic1"},
		// OTN_WSS key is the bare index; OTN_WSS_POWER_SPECTRUM key is index|lower|upper.
		// Slot = index / 100 in both cases.
		{"OTN_WSS", "131", "asic0"},
		{"OTN_WSS", "161", "asic0"},
		{"OTN_WSS", "221", "asic1"},
		{"OTN_WSS_POWER_SPECTRUM", "131|193775000|193775000", "asic0"},
		{"OTN_WSS_POWER_SPECTRUM", "261|193775000|193775000", "asic1"},
		{"OTN_WSS", "99", "host"},
		// Chassis-level platform and system entities have no rule → host.
		{"FAN_TABLE", "FAN-1-11", "host"},
		{"PSU_TABLE", "PSU-1-6", "host"},
		{"CU_TABLE", "CU-1", "host"},
		{"CURALARM_TABLE", "ALARM1", "host"},
	}
	for _, tc := range cases {
		t.Run(tc.table+"/"+tc.entity, func(t *testing.T) {
			if got := GetMDBNameFromEntity(tc.entity); got != tc.want {
				t.Errorf("%s|%s: got %q want %q", tc.table, tc.entity, got, tc.want)
			}
		})
	}
}

func TestEntityNamespace_compactOptionalRule(t *testing.T) {
	withMultiAsicNamespaces(t)
	withEntityNamespaceFile(t, `{
  "rules": [
    {"match": "^AMPLIFIER-\\d+-(\\d+)-", "slot_group": 1, "slot_offset": 0},
    {"match": "^ATTENUATOR-\\d+-(\\d+)-", "slot_group": 1, "slot_offset": 0},
    {"match": "^[A-Z]+(\\d+)-", "slot_group": 1, "slot_offset": 1}
  ]
}`, false)

	cases := map[string]string{
		"AMPLIFIER-1-1-1":  "asic0",
		"ATTENUATOR-1-2-1": "asic1",
		"OA0-0":            "asic0",
		"OA1-0":            "asic1",
		"VOA0-1":           "asic0",
	}
	for name, want := range cases {
		if got := GetMDBNameFromEntity(name); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
}
