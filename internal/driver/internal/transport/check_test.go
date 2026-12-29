package transport

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestConfigHelp(t *testing.T) {
	for _, mode := range []string{"(config) #", "#"} {
		var in bytes.Buffer
		pr, pw := io.Pipe()
		cli := CLI{Hostname: "leaf", in: &in, out: pr}
		go func() {
			defer pw.Close()
			io.WriteString(pw, "configure terminal\r\nleaf [standalone: master] "+mode+" ")
			if mode != "#" {
				io.WriteString(pw, "12 - 12111 KBs value\n")
			}
		}()
		help, err := cli.ConfigHelp("example maximum-absolute")
		if mode == "#" {
			if err == nil || in.String() != "configure terminal\n" {
				t.Fatal(in.String(), err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(help).ReadString('\n')
		if !strings.Contains(line, "12111") || in.String() != "configure terminal\nexample maximum-absolute ?" {
			t.Fatal(in.String(), line)
		}
	}
}
func TestCheckOutput(t *testing.T) {
	results := RunChecks([]string{"show qos", "show pfc", "show port", "more"}, func(cmd string) (string, error) {
		switch cmd {
		case "show qos":
			return "show qos\nTC 3\n", nil
		case "show pfc":
			return "% Permission denied", nil
		}
		return "", errors.New("private data")
	})
	if len(results) != 3 || results[0].Output != "TC 3" || results[0].Failed || !results[1].Failed || !results[2].Failed || strings.Contains(results[2].Output, "private") {
		t.Fatal(results)
	}
}
