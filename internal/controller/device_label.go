package controller

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/luscis/goroce/internal/driver"
)

var (
	serverLabel = regexp.MustCompile(`(?i)^NODE-[0-9]+(-[0-9]+)*$`)
	switchLabel = regexp.MustCompile(`(?i)^(LEAF|SPINE|CORE)-([A-Z][0-9]+|[0-9]+(-[0-9]+)*)$`)
)

const (
	serverLabelError = "服务器编号示例 NODE-001 或 NODE-15-3，可留空使用主机名"
	switchLabelError = "交换机编号示例 LEAF-A0、SPINE-B0 或 CORE-15-3，可留空使用主机名"
)

func labelWarning(mode, name string) string {
	if strings.HasPrefix(mode, "linux-") {
		if !serverLabel.MatchString(name) {
			return serverLabelError
		}
	} else if !switchLabel.MatchString(name) {
		return switchLabelError
	}
	return ""
}

// The inventory and invitation tables require unique names before any SSH
// access is possible. Reserve a stable, filename-safe key until the first
// hostname arrives. Later scans must not rename an established device.
func pendingLabel(target string) string {
	digest := sha256.Sum256([]byte(target))
	return fmt.Sprintf("pending-%x", digest[:8])
}

func usableHostname(host string) bool {
	return len(host) <= 253 && sshHost.MatchString(host)
}

func snapshotHostname(s *driver.Snapshot) string {
	if s == nil || s.BeforeJoin {
		return ""
	}
	if s.Hostname != "" {
		return s.Hostname
	}
	if s.Hardware != nil {
		return s.Hardware.Hostname
	}
	return ""
}

func labelTaken(tx *sql.Tx, name string, id int64) (bool, error) {
	var taken bool
	err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE name=? COLLATE NOCASE AND id<>?)", name, id).Scan(&taken)
	return taken, err
}
