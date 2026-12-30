package controller

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
)

// Exercise the task queue and pinned SSH transport without running systemctl
// or applying settings to the test host.
func TestProvisionLosslessService(t *testing.T) {
	for _, mode := range []string{"no-rdma", "no-interfaces", "no-policy", "install-only", "apply", "failed-restore"} {
		t.Run(mode, func(t *testing.T) { provisionLosslessService(t, mode) })
	}
}

func provisionLosslessService(t *testing.T, mode string) {
	i, h := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	bin := i.bins["amd64"]
	var transfers atomic.Int32
	ports := `"Interfaces":[{"Name":"eth0","PCI":"0000:03:00.0","RDMA":{"Device":"mlx5_0"},"QoS":{"NP":true,"RP":false}},{"Name":"vf","VirtualFunction":true,"RDMA":{"Device":"mlx5_1"}}]`
	switch mode {
	case "no-rdma":
		ports = `"Interfaces":[{"Name":"eth0"},{"Name":"vf","VirtualFunction":true,"RDMA":{"Device":"mlx5_1"}}]`
	case "no-interfaces":
		ports = `"Interfaces":[]`
	}
	missing := `{"NetworkServices":{"Network":{"LoadState":"not-found"},"Lossless":{"Name":"goroce.service","LoadState":"not-found"}},` + ports + `}`
	ready := `{"NetworkServices":{"Network":{"LoadState":"not-found"},"Lossless":{"Name":"goroce.service","LoadState":"loaded","ActiveState":"active","UnitFileState":"enabled"}},` + ports + `}`
	addr := nodeSSHWithInstall(t, host, i.signer.PublicKey(), false, func(c ssh.Channel, command string) {
		switch {
		case strings.Contains(command, "print(availability())"):
			fmt.Fprintln(c, "amd64")
		case strings.Contains(command, "sys.stdin.buffer, True"):
			input, err := io.ReadAll(c)
			header, binary, _ := bytes.Cut(input, []byte("\n"))
			var payload struct {
				Arch, SHA256 string
				Policy       struct {
					Version int
					Ports   []struct{ Name, PCI, IB string }
					QoS     *driver.QoS
				}
			}
			if err != nil || !bytes.Equal(binary, bin.data) || json.Unmarshal(header, &payload) != nil ||
				payload.SHA256 != bin.digest || payload.Arch != "amd64" || payload.Policy.Version != 1 ||
				!strings.Contains(command, "ExecStart=/usr/local/libexec/goroce restore-lossless") {
				t.Error("unexpected service installation payload")
				return
			}
			p := payload.Policy
			if mode == "apply" || mode == "failed-restore" {
				if len(p.Ports) != 1 || p.Ports[0].Name != "eth0" || p.Ports[0].IB != "mlx5_0" ||
					p.Ports[0].PCI != "0000:03:00.0" || p.QoS == nil || p.QoS.Validate(false) != nil || !*p.QoS.NP || *p.QoS.RP {
					t.Error("missing saved PF policy")
				}
			} else if p.Ports == nil || len(p.Ports) != 0 || p.QoS != nil {
				t.Error("expected an empty configuration for service-only installation")
			}
			transfers.Add(1)
			if mode == "failed-restore" {
				fmt.Fprintln(c.Stderr(), "sensitive SSH stderr")
				fmt.Fprintln(c, `{"Step":"enable","Exit":1,"Result":"exit-code","ExecMainStatus":1,"Removed":true,
					"Restore":{"Status":"preflight","Port":1,"Stage":"NP","Reason":"missing","Phase":"sensitive","Detail":"sensitive"}}`)
				c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{1}))
				c.Close()
				return
			}
			fmt.Fprintln(c, "installed")
		default:
			fmt.Fprint(c, ready)
		}
	})
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,target,access_method,snapshot,revision) VALUES('worker','linux-ssh',?,'join',?,3)", addr, missing); err != nil {
		t.Fatal(err)
	}
	if _, err := i.db.Exec("INSERT INTO managed_nodes VALUES(1,'collector',?)", host.PublicKey().Marshal()); err != nil {
		t.Fatal(err)
	}
	const path = "devices/1/lossless-service"
	req := serviceRequest{DeviceRevision: 3}
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "apply-only", "Days": 1, "Permissions": []string{"apply"}}, 201, &token)
	qosCall(t, h, "POST", path, token.Token, req, 403, nil)
	qosCall(t, h, "POST", path, scenarioToken, serviceRequest{DeviceRevision: 2}, 409, nil)
	qosCall(t, h, "POST", path, scenarioToken, serviceRequest{DeviceRevision: 3, Confirm: true}, 400, nil)
	var plan servicePreview
	qosCall(t, h, "POST", path, scenarioToken, req, 200, &plan)
	if plan.QoS != nil || len(plan.Ports) != 0 || plan.Arch != "amd64" || plan.SHA256 != bin.digest || len(plan.Digest) != 64 || transfers.Load() != 0 {
		t.Fatal(plan)
	}
	on, off := true, false
	p := policy{QoS: &driver.QoS{NP: &on, RP: &off}}
	save := func() { qosCall(t, h, "PUT", "qos?id=1&name=worker", scenarioToken, p, 200, &p) }
	confirm := func(want string) configTask {
		t.Helper()
		var task configTask
		qosCall(t, h, "POST", path, scenarioToken, serviceRequest{DeviceRevision: 3, Confirm: true, Digest: plan.Digest, InstallOnly: mode == "install-only"}, 202, &task)
		for until := time.Now().Add(5 * time.Second); task.Finished == 0 && time.Now().Before(until); {
			time.Sleep(10 * time.Millisecond)
			qosCall(t, h, "GET", fmt.Sprintf("tasks/%d", task.ID), scenarioToken, nil, 200, &task)
		}
		if task.State != want {
			t.Fatalf("task: %+v", task)
		}
		return task
	}
	if mode == "apply" || mode == "install-only" || mode == "failed-restore" {
		save()
		confirm("failed")
		if transfers.Load() != 0 {
			t.Fatal("applied stale preview")
		}
		qosCall(t, h, "POST", path, scenarioToken, req, 200, &plan)
		if len(plan.Ports) != 1 || plan.QoS == nil {
			t.Fatal("missing applicable policy")
		}
	}
	if mode == "failed-restore" {
		task := confirm("failed")
		for _, part := range []string{"已清理", "eth0 预检失败", "/sys/class/net/eth0/ecn/roce_np/enable/3",
			"未写入任何网卡配置", "systemctl enable --now goroce.service · exit=1", "ExecMainStatus=1", "Stage=NP Reason=missing"} {
			if !strings.Contains(task.Error, part) || strings.Contains(task.Error, "sensitive") {
				t.Fatalf("unexpected task log: %s", task.Error)
			}
		}
		var page struct{ Items []configTask }
		qosCall(t, h, "GET", "tasks", scenarioToken, nil, 200, &page)
		if len(page.Items) == 0 || page.Items[0].Error != task.Error {
			t.Fatal("missing log in task list")
		}
		return
	}
	confirm("succeeded")
	if transfers.Load() != 1 {
		t.Fatal("expected exactly one transfer")
	}
	qosCall(t, h, "POST", path, scenarioToken, serviceRequest{DeviceRevision: 4}, 409, nil)
}
