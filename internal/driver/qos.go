package driver

import "fmt"

// QoS describes RoCE priority 3. Nil means unobserved on reads, unmanaged on writes.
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
