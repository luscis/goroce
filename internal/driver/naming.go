package driver

import "fmt"

// PortPrefix is for planned, unsplit ports. Live interfaces retain their NOS names.
func PortPrefix(profile string) (string, error) {
	switch profile {
	case "nexus-nxos", "nvidia-onyx":
		return "Eth1/", nil
	case NetworkOSE550:
		return "eth-0-", nil
	case H3CComware:
		return "", nil // Mixed port types use the discovered slot and port names.
	case HuaweiS5720S:
		return "GigabitEthernet0/0/", nil
	case MaipuNSS5820:
		return "te0/", nil
	case "", "generic":
		return "P", nil
	default:
		return "", fmt.Errorf("unknown port naming profile %q", profile)
	}
}
