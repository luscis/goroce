package transport

import (
	"bufio"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestDiagnosticCommandFrames(t *testing.T) {
	for _, mode := range []string{"linux-ssh", "sonic-ssh"} {
		t.Run(mode, func(t *testing.T) {
			script := `python3() { if [ -z "$called" ]; then called=1; return 1; fi; echo interfaces-result; }
show() { echo counters-result; }
` + SamplingCommand(map[string]string{"linux-ssh": "python3", "sonic-ssh": "show interfaces counters"}[mode])
			cmd := exec.Command("sh", "-c", script)
			cmd.Stdin = strings.NewReader("sample\nsample\n")
			data, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(bytes.NewReader(data))
			for n := 0; n < 2; n++ {
				frame, err := readSample(reader)
				if mode != "sonic-ssh" && n == 0 {
					if err == nil {
						t.Fatal("collector failure went unnoticed")
					}
					continue
				}
				want := "counters-result"
				if mode != "sonic-ssh" {
					want = "interfaces-result"
				}
				if err != nil || strings.TrimSpace(string(frame)) != want {
					t.Fatal(string(frame), err)
				}
			}
		})
	}
}
