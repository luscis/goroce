package controller

import (
	"database/sql"
	"fmt"

	"github.com/luscis/goroce/internal/driver"
)

const (
	accessJoin   = "join"
	accessSSH    = "ssh"
	accessTelnet = "telnet"
)

// The only proof of a completed Join is the server-side SSH host binding.
// Clients can request enrollment, never assert a registered or online state.
func normalizeAccess(mode, method string) (string, string, error) {
	switch mode {
	case "linux-enrolled", "linux-managed": // older clients
		if method == "" {
			method = accessJoin
		}
		if method == accessJoin {
			return driver.LinuxSSH, method, nil
		}
	case "linux-inventory":
		if method == "" || method == accessSSH {
			return driver.LinuxSSH, accessSSH, nil
		}
	case driver.LinuxSSH:
		if method == "" {
			method = accessSSH
		}
		if method == accessSSH || method == accessJoin {
			return mode, method, nil
		}
	default:
		if driver.IsSwitch(mode) {
			if method == "" {
				method = driver.DefaultSwitchProtocol(mode)
			}
			if method == accessSSH || method == accessTelnet {
				return mode, method, nil
			}
		} else if method == "" {
			return mode, "", nil
		}
	}
	return "", "", fmt.Errorf("invalid access method %q for driver %q", method, mode)
}

func (a asset) connectionStatus(registered bool) string {
	switch {
	case a.Driver != driver.LinuxSSH:
		return ""
	case a.AccessMethod == accessJoin && !registered:
		return "pending"
	case a.Sync != nil && a.Sync.Failed:
		return "offline"
	case a.Snapshot != nil && !a.Snapshot.BeforeJoin:
		return "connected"
	default:
		return "unverified"
	}
}

// The schema installer recreates the triggers before committing. A driver
// rename must not revoke Join credentials, pending scripts or network plans.
func migrateLinuxAccess(tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('devices') WHERE name='access_method')").Scan(&exists); err != nil || exists {
		return err
	}
	_, err := tx.Exec(`
 ALTER TABLE devices ADD COLUMN access_method TEXT NOT NULL DEFAULT '';
 DROP TRIGGER IF EXISTS replace_network_target;
 DROP TRIGGER IF EXISTS replace_network;
 DROP TRIGGER IF EXISTS revoke_on_edit;
 DROP TRIGGER IF EXISTS revoke_node_scan;
 UPDATE port_policy SET scope='asset/'||d.id||'/linux-ssh/'||d.target
 FROM devices AS d WHERE d.driver IN ('linux-inventory','linux-managed','linux-enrolled')
 AND scope='asset/'||d.id||'/'||d.driver||'/'||d.target;
 UPDATE devices SET driver='linux-ssh',revision=revision+1,
 access_method=CASE WHEN driver IN ('linux-enrolled','linux-managed') THEN 'join' ELSE 'ssh' END
 WHERE driver IN ('linux-inventory','linux-managed','linux-enrolled','linux-ssh');`)
	if err != nil {
		return fmt.Errorf("migrate Linux access methods: %w", err)
	}
	return nil
}

// Configuration writes require a bound identity even when legacy SSH aliases
// are enabled for read-only inventory collection.
func linuxWriteTarget(tx *sql.Tx, id int64) (asset, []byte, bool) {
	a := asset{ID: id}
	var raw []byte
	var registered bool
	err := tx.QueryRow(`SELECT d.driver,d.access_method,d.target,d.snapshot,coalesce(c.credential,0),m.id IS NOT NULL
 FROM devices d LEFT JOIN device_credentials c ON c.device=d.id
 LEFT JOIN managed_nodes m ON m.id=d.id WHERE d.id=?`, id).
		Scan(&a.Driver, &a.AccessMethod, &a.Target, &raw, &a.CredentialID, &registered)
	return a, raw, err == nil && a.Driver == driver.LinuxSSH &&
		(a.AccessMethod == accessJoin && registered || a.AccessMethod == accessSSH && a.CredentialID != 0)
}
