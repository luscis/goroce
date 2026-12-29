package model

import (
	"fmt"
	"strconv"
	"strings"
)

type PortSettings struct {
	Allowed   string `json:",omitempty"`
	Tagged    string `json:",omitempty"`
	Untagged  string `json:",omitempty"`
	ReadOnly  bool   `json:",omitempty"`
	Aggregate string `json:",omitempty"`
	PVID      int    `json:",omitempty"`
	LACP      string `json:",omitempty"`
	Group     int    `json:",omitempty"`
	LLDP      string `json:",omitempty"`
	Mode      string `json:",omitempty"`
	VLANs     string `json:",omitempty"`
}

// PortConflict describes a live configuration that prevents a requested change.
type PortConflict string

func (e PortConflict) Error() string { return string(e) }

type PortRequest struct {
	MigrateVLAN, EnableLACP bool
	Feature                 string
	Ports                   []string
	Targets                 map[string]PortSettings
	Digest                  string
}

type PortPlan struct {
	Revision       int64                   `json:",omitempty"`
	MemberVLANs    map[string]PortSettings `json:",omitempty"`
	GroupVLAN      *PortSettings           `json:",omitempty"`
	DeviceRevision int64                   `json:",omitempty"`
	Global         bool
	Ports          map[string]PortSettings
	Commands       []string `json:",omitempty"`
	Digest         string   `json:",omitempty"`
}

// Zero preserves the observed PVID. An explicit 1 resets the default.
func ValidatePVID(mode, tags string, id int) error {
	if id == 0 {
		return nil
	}
	if mode == "trunk" && id >= 1 && id <= 4094 {
		for _, part := range strings.Split(tags, ",") {
			a, b, ranged := strings.Cut(part, "-")
			lo, _ := strconv.Atoi(a)
			hi := lo
			if ranged {
				hi, _ = strconv.Atoi(b)
			}
			if lo <= id && id <= hi {
				return nil
			}
		}
	}
	return fmt.Errorf("Trunk PVID 必须为允许列表内的 VLAN（1–4094）")
}

func NormalizeVLANs(mode, raw string) (string, error) {
	if mode == "" && raw == "" {
		return "", nil
	}
	bad := fmt.Errorf("Access 需要一个 VLAN，Trunk 支持逗号及范围，例如 120,130-135。有效范围为 1–4094")
	if (mode != "access" && mode != "trunk") || len(raw) > 512 {
		return "", bad
	}
	var tags [4096]bool
	for _, item := range strings.Split(raw, ",") {
		a, b, ranged := strings.Cut(strings.TrimSpace(item), "-")
		lo, err := strconv.Atoi(a)
		if err != nil || lo < 1 || lo > 4094 || a != strconv.Itoa(lo) {
			return "", bad
		}
		hi := lo
		if ranged {
			hi, err = strconv.Atoi(b)
			if err != nil || hi <= lo || hi > 4094 || b != strconv.Itoa(hi) {
				return "", bad
			}
		}
		for i := lo; i <= hi; i++ {
			if tags[i] {
				return "", fmt.Errorf("VLAN %d 重复", i)
			}
			tags[i] = true
		}
	}
	var out []string
	for i := 1; i <= 4094; i++ {
		if !tags[i] {
			continue
		}
		start := i
		for tags[i+1] {
			i++
		}
		part := strconv.Itoa(start)
		if i > start {
			part += "-" + strconv.Itoa(i)
		}
		out = append(out, part)
	}
	s := strings.Join(out, ",")
	if mode == "access" && strings.ContainsAny(s, ",-") {
		return "", bad
	}
	return s, nil
}
