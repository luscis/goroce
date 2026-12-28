package ethernet

import (
	"regexp"
	"strings"
)

var portName = regexp.MustCompile(`^Eth(ernet)?[0-9]+/[0-9]+(/[0-9]+)?$`)

func Short(port string) string { return strings.Replace(port, "Ethernet", "Eth", 1) }

func Valid(name string) bool { return portName.MatchString(name) }
