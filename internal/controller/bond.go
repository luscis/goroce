package controller

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
)

var bondName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,14}$`)
var bondPCI = regexp.MustCompile(`(?i)^((?:[0-9a-f]{4}:)?[0-9a-f]{2}:[0-9a-f]{2})\.[0-7]$`)

type bondPair struct {
	Card    string
	Members [2]string
}

func physicalCard(nic driver.Interface) string {
	card := strings.TrimSpace(nic.Card)
	if card == "" {
		pci := nic.PCI
		if pci == "" && nic.RDMA != nil {
			pci = nic.RDMA.PCI
		}
		if match := bondPCI.FindStringSubmatch(pci); match != nil {
			card = strings.ToLower(match[1])
		}
	}
	return card
}

// Count every physical port before filtering occupied or inactive ones.
// Two free ports on a four-port card do not make it a dual-port card.
func bondPairs(nics []driver.Interface) []bondPair {
	cards := map[string][]string{}
	for _, nic := range nics {
		if nic.VirtualFunction {
			continue
		}
		card := physicalCard(nic)
		if card != "" {
			cards[card] = append(cards[card], nic.Name)
		}
	}
	var pairs []bondPair
	for _, card := range keys(cards) {
		names := cards[card]
		if len(names) == 2 && names[0] != "" && names[1] != "" && names[0] != names[1] {
			pairs = append(pairs, bondPair{card, [2]string{names[0], names[1]}})
		}
	}
	return pairs
}

// Only server-facing groups have a NIC constraint. Switch uplinks retain
// their own group rules.
func checkServerPairs(tx *sql.Tx, switchID int64, ports portMap, changed []string) error {
	groups := map[int]bool{}
	for _, name := range changed {
		if group := ports[name].Group; group > 0 {
			groups[group] = true
		}
	}
	if len(groups) == 0 {
		return nil
	}
	var raw []byte
	var sw driver.Snapshot
	if tx.QueryRow("SELECT snapshot FROM devices WHERE id=?", switchID).Scan(&raw) != nil || json.Unmarshal(raw, &sw) != nil {
		return fmt.Errorf("请重新扫描交换机")
	}
	peers := map[string]driver.Neighbor{}
	for _, n := range sw.Neighbors {
		if !groups[ports[n.Local].Group] {
			continue
		}
		if prev, ok := peers[n.Local]; ok && prev != n {
			return fmt.Errorf("%s LLDP 接线冲突", n.Local)
		}
		peers[n.Local] = n
	}
	for group := range groups {
		var peer string
		var members []string
		for port, cfg := range ports {
			if cfg.Group != group {
				continue
			}
			n := peers[port]
			if n.Remote != "" {
				if peer != "" && peer != n.Remote {
					return fmt.Errorf("聚合成员须接入同一对端")
				}
				peer = n.Remote
			}
			members = append(members, n.Port)
		}
		var node driver.Snapshot
		err := tx.QueryRow("SELECT snapshot FROM devices WHERE name=? AND driver LIKE 'linux-%'", peer).Scan(&raw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil || json.Unmarshal(raw, &node) != nil {
			return fmt.Errorf("请先扫描服务器 %s", peer)
		}
		if !slices.ContainsFunc(bondPairs(node.Interfaces), func(p bondPair) bool {
			return len(members) == 2 && members[0] != members[1] &&
				slices.Contains(p.Members[:], members[0]) && slices.Contains(p.Members[:], members[1])
		}) {
			return fmt.Errorf("聚合组 %d 必须连接到 %s 同一张双口网卡的两个物理口", group, peer)
		}
	}
	return nil
}

func validBond(b driver.Bond) error {
	if !bondName.MatchString(b.Name) || b.Name == "lo" || b.Name == "all" || b.Name == "default" {
		return fmt.Errorf("Bond 名称应以字母开头，限 15 位字母、数字、下划线和短横线")
	}
	if b.Remove {
		if len(b.Members) != 0 || b.Mode != "" || b.Primary != "" || b.Hash != "" || b.Rate != "" || b.MIIMon != 0 || b.UpDelay != 0 || b.DownDelay != 0 {
			return fmt.Errorf("解除聚合只需指定 Bond 名称")
		}
		return nil
	}
	if len(b.Members) != 2 || b.Members[0] == b.Members[1] {
		return fmt.Errorf("Bond 只能使用同一张双口网卡的两个物理口")
	}
	if b.MIIMon < 1 || b.MIIMon > 60000 {
		return fmt.Errorf("链路检测间隔为 1–60000 ms")
	}
	for _, delay := range []int{b.UpDelay, b.DownDelay} {
		if delay < 0 || delay > 60000 || delay%b.MIIMon != 0 {
			return fmt.Errorf("链路延迟须为检测间隔的整数倍，范围为 0–60000 ms")
		}
	}
	switch b.Mode {
	case "802.3ad":
		if !slices.Contains([]string{"layer2", "layer2+3", "layer3+4", "encap2+3", "encap3+4"}, b.Hash) || (b.Rate != "fast" && b.Rate != "slow") || b.Primary != "" {
			return fmt.Errorf("请核对 LACP 哈希策略和速率")
		}
	case "active-backup":
		if b.Primary != "" && !slices.Contains(b.Members, b.Primary) || b.Hash != "" || b.Rate != "" {
			return fmt.Errorf("主备模式的首选端口须为成员口或留空")
		}
	default:
		return fmt.Errorf("仅支持 802.3ad 和 active-backup")
	}
	return nil
}

// Rebuild the parent set for IP ownership without
// overwriting the observed interfaces used for cabling and diagnostics.
func (d *policyDevice) bondParents(bonds []driver.Bond) error {
	if len(bonds) == 0 {
		return nil
	}
	if d.sw || len(d.nics) == 0 {
		return fmt.Errorf("请先扫描已接入服务器")
	}
	physical := map[string]driver.Interface{}
	partners := map[string]string{}
	for _, pair := range bondPairs(d.nics) {
		a, b := pair.Members[0], pair.Members[1]
		partners[a], partners[b] = b, a
	}
	owners := map[string]string{}
	changed := map[string]bool{}
	for _, n := range d.nics {
		physical[n.Name] = n
	}
	for _, b := range bonds {
		if err := validBond(b); err != nil {
			return err
		}
		if _, ok := physical[b.Name]; ok || changed[b.Name] {
			return fmt.Errorf("%s 接口名称重复", b.Name)
		}
		changed[b.Name] = true
		for _, name := range b.Members {
			n, ok := physical[name]
			if !ok || name == "" || owners[name] != "" || n.Bond != "" && n.Bond != b.Name {
				return fmt.Errorf("%s 不存在、重复或已加入其他 Bond", name)
			}
			owners[name] = b.Name
		}
		if !b.Remove && partners[b.Members[0]] != b.Members[1] {
			return fmt.Errorf("Bond 只能使用同一张双口网卡的两个物理口")
		}
	}
	d.network = map[string]bool{}
	for _, n := range d.nics {
		parent := owners[n.Name]
		if n.Bond != "" && !changed[n.Bond] {
			parent = n.Bond
		}
		if parent == "" {
			parent = n.Name
		}
		d.network[parent] = true
	}
	return nil
}

func bondTarget(tx *sql.Tx, id int64, name, bond string, revision int64) (driver.BondState, error) {
	var state driver.BondState
	var p networkPolicy
	var raw []byte
	d, err := resolvePolicy(tx, id, "", name)
	if err != nil || d.sw || id <= 0 || tx.QueryRow("SELECT body FROM network_policy WHERE realm='asset' AND asset=?", id).Scan(&raw) != nil || json.Unmarshal(raw, &p) != nil || p.Revision != revision {
		return state, fmt.Errorf("请重新读取服务器网络目标")
	}
	if err = d.bondParents(p.Bonds); err != nil {
		return state, err
	}
	if _, err = p.validate(d); err != nil {
		return state, err
	}
	for _, b := range p.Bonds {
		if b.Name == bond {
			state.Bond = b
		}
	}
	if state.Bond.Name == "" {
		return state, fmt.Errorf("请先保存 Bond 目标")
	}
	for _, l := range p.Links {
		if l.Interface != bond {
			continue
		}
		state.Links = append(state.Links, l)
	}
	return state, nil
}

func allowedTag(s string, tag int) bool {
	for _, v := range strings.Split(s, ",") {
		a, b, ok := strings.Cut(v, "-")
		lo, _ := strconv.Atoi(a)
		hi := lo
		if ok {
			hi, _ = strconv.Atoi(b)
		}
		if tag >= lo && tag <= hi {
			return true
		}
	}
	return false
}

func checkPartner(target driver.BondState, v switchPort) error {
	if target.Bond.Remove {
		return nil
	}
	if target.Bond.Mode == "active-backup" && v.Group != 0 {
		return fmt.Errorf("主备模式要求交换机端口独立，先退出聚合组并关闭 LACP")
	}
	if target.Bond.Mode == "802.3ad" && v.LACP == "off" {
		return fmt.Errorf("对端未启用 LACP")
	}
	for _, l := range target.Links {
		if l.VLAN > 0 && v.Mode != "" && (v.Mode != "trunk" || !allowedTag(v.VLANs, l.VLAN)) {
			return fmt.Errorf("交换机未放通 VLAN %d", l.VLAN)
		}
	}
	return nil
}

// For real switches only saved targets are available. Reject contradictory
// peers; do not present missing readback as a verified switch configuration.
func checkBondPeers(tx *sql.Tx, name string, snap driver.Snapshot, goal driver.BondState) error {
	if goal.Bond.Remove {
		return nil
	}
	var group int
	var peer string
	for _, port := range goal.Bond.Members {
		var match driver.Neighbor
		for _, n := range snap.Neighbors {
			if n.Local != port {
				continue
			}
			if match.Remote != "" && match != n {
				return fmt.Errorf("%s LLDP 接线冲突", port)
			}
			match = n
		}
		if match.Remote == "" {
			if goal.Bond.Mode == "802.3ad" {
				return fmt.Errorf("%s 未发现 LACP 对端，请先扫描", port)
			}
			continue
		}
		var id int64
		var raw []byte
		if tx.QueryRow(`SELECT min(id),min(snapshot) FROM devices WHERE driver IN ('sonic-ssh','nxos-ssh','onyx-ssh','nvidia-msn2010-cb2f','cisco-93180yc-fx3','maipu-nss5820-54xqfp','huawei-s5720s-28p-si-ac','h3c-comware7','networkos-e550-24t16x','fakenos')
 AND (name=? OR json_extract(snapshot,'$.Hostname')=?) HAVING count(*)=1`, match.Remote, match.Remote).Scan(&id, &raw) != nil {
			if goal.Bond.Mode == "802.3ad" {
				return fmt.Errorf("请先接入对端交换机 %s", match.Remote)
			}
			continue
		}
		var sw driver.Snapshot
		if json.Unmarshal(raw, &sw) != nil {
			return fmt.Errorf("请重新扫描 %s", match.Remote)
		}
		for _, n := range sw.Neighbors {
			if n.Local == match.Port && ((n.Remote != name && n.Remote != snapshotHostname(&snap)) || n.Port != port) {
				return fmt.Errorf("%s 反向接线不一致", port)
			}
		}
		targets, err := readPortTargets(tx, id)
		if err != nil {
			return err
		}
		v := targets.Ports[match.Port]
		if err := checkPartner(goal, v); err != nil {
			return fmt.Errorf("%s %s · %w", match.Remote, match.Port, err)
		}
		if goal.Bond.Mode == "802.3ad" {
			if v.Group <= 0 || group != 0 && (group != v.Group || peer != match.Remote) {
				return fmt.Errorf("请为同一交换机的所有 LACP 对端保存相同聚合组")
			}
			group, peer = v.Group, match.Remote
		}
	}
	return nil
}
