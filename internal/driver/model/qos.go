package model

import "fmt"

// QoS covers RDMA data on UP 3 and server NP/RP on UP 3.
// Nil means unobserved on reads, unmanaged on writes.
type QoS struct {
	NP          *bool `json:",omitempty"`
	RP          *bool `json:",omitempty"`
	Marking     *bool `json:",omitempty"`
	MinKiB      int   `json:",omitempty"`
	MaxKiB      int   `json:",omitempty"`
	Probability int   `json:",omitempty"`
	PFC         *bool `json:",omitempty"`
}

func (q QoS) Validate(sw bool) error {
	thresholds := q.MinKiB != 0 || q.MaxKiB != 0 || q.Probability != 0
	if !sw {
		if q.NP == nil || q.RP == nil || q.Marking != nil || thresholds {
			return fmt.Errorf("网卡需指定 ECN NP 和 RP，不能使用交换机阈值")
		}
		return nil
	}
	if q.Marking == nil || q.NP != nil || q.RP != nil {
		return fmt.Errorf("交换机需指定 ECN 标记开关，不能设置网卡 NP 或 RP")
	}
	if !*q.Marking {
		if thresholds {
			return fmt.Errorf("关闭 ECN 标记时请移除阈值和概率")
		}
		return nil
	}
	if q.MinKiB < 0 || q.MinKiB >= q.MaxKiB || q.MaxKiB > 1<<30 || q.Probability < 1 || q.Probability > 100 {
		return fmt.Errorf("需满足 0 ≤ Kmin < Kmax ≤ 1073741824 KiB，标记概率为 1–100%%")
	}
	return nil
}

// RoCEQoS is read-only PF classification data. Zero is a valid DSCP, ToS
// or priority, so absent observations must stay distinct from zero.
type RoCEQoS struct {
	ECNPriority    int         `json:",omitempty"`
	MissingECN     []string    `json:",omitempty"` // UP 3 sysfs controls confirmed absent, never inferred from unreadable values.
	Trust          string      `json:",omitempty"`
	CMAToS         *int        `json:",omitempty"`
	CNPDSCP        *int        `json:",omitempty"`
	DSCPToPriority map[int]int `json:",omitempty"`
}

// OnyxQoS preserves observations which don't fit a writable QoS target.
// Thresholds keep their units (KB or %). Onyx does not report probability.
type OnyxQoS struct {
	// Upper bound from CLI help for this port and TC, independent of Maximum.
	KmaxLimitKiB int    `json:",omitempty"`
	Mode         string `json:",omitempty"`
	Trust        string `json:",omitempty"`
	TrafficClass *int   `json:",omitempty"`
	PFCAdmin     string `json:",omitempty"`
	PFCOper      string `json:",omitempty"`
	Minimum      string `json:",omitempty"`
	Maximum      string `json:",omitempty"`
}

// NXQoS records the source policy for qos-group 3. The ingress mapping
// from CoS/DSCP to qos-group is independent and is not inferred here.
type NXQoS struct {
	PFCAdmin string `json:",omitempty"`
	PFCOper  string `json:",omitempty"`
	System   bool   `json:",omitempty"`
	Policy   string `json:",omitempty"`
	Class    string `json:",omitempty"`
	Minimum  string `json:",omitempty"`
	Maximum  string `json:",omitempty"`
	Weight   *int   `json:",omitempty"`
}
