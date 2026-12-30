package linux

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

//go:embed service.py
var installService string

//go:embed goroce.service
var losslessUnit string

var serviceScript = installService + "\ninstall_service(" + strconv.Quote(losslessUnit) + ", sys.stdin.buffer, "

// InstallLocalService copies the verified Join executable, never referencing
// the writable home directory or temporary download from the system unit.
func InstallLocalService(exe string) error {
	f, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer f.Close()
	args := []string{"-I", "-c", serviceScript + "False)"}
	run := func(cmd *exec.Cmd) error {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = f, os.Stdout, os.Stderr
		return cmd.Run()
	}
	err = run(exec.Command("python3", args...))
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 77 { // EX_NOPERM
		return err
	}
	if err := run(exec.Command("sudo", append([]string{"-n", "/usr/bin/python3"}, args...)...)); err != nil {
		return fmt.Errorf("installation requires root or non-interactive sudo: %w", err)
	}
	return nil
}

func RestoreLossless() error {
	cmd := exec.Command("/usr/bin/python3", "-I", "-c", losslessScript+"\nrestore()")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func ServiceArchitecture(ctx context.Context, dev model.Driver) (string, error) {
	d, ok := dev.(device)
	if !ok || d.shell.Config == nil {
		return "", errors.New("需要绑定 SSH 身份的 Linux 节点")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := d.shell.Run(ctx, d.shell.Target, pythonCommand(installService+"\nprint(availability())"))
	if err != nil {
		return "", serviceSSHError(ctx, "检查节点服务与架构", err)
	}
	switch arch := strings.TrimSpace(string(out)); arch {
	case "amd64", "arm64":
		return arch, nil
	case "roce-checker.service", "goroce.service":
		return "", fmt.Errorf("节点已有 %s，请重新扫描", arch)
	case "unsupported":
		return "", errors.New("仅支持 Linux amd64 和 arm64 节点")
	default:
		return "", errors.New("无法确认节点 systemd 服务状态，请重新扫描")
	}
}

// InstallService accepts only the controller's selected binary and validated
// PF policy. Neither the policy nor the binary is interpolated into the command.
func InstallService(ctx context.Context, dev model.Driver, arch, digest string, binary []byte, interfaces []model.Interface, q *model.QoS) error {
	d, ok := dev.(device)
	if !ok || d.shell.Config == nil || len(binary) == 0 {
		return errors.New("无效的节点或程序")
	}
	ports := []nicTarget{}
	if q != nil {
		ports = nicTargets(interfaces)
		if len(ports) == 0 || q.Validate(false) != nil {
			return errors.New("无效的无损配置或物理口")
		}
	}
	var header bytes.Buffer
	err := json.NewEncoder(&header).Encode(map[string]any{
		"Arch": arch, "SHA256": digest,
		"Policy": map[string]any{"Version": 1, "Ports": ports, "QoS": q},
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := `if [ "$(id -u)" = 0 ]; then set --; else set -- sudo -n; fi; "$@" /usr/bin/python3 -I -c ` +
		"'" + strings.ReplaceAll(serviceScript+"True)", "'", "'\\''") + "'"
	out, err := d.shell.RunInput(ctx, cmd, io.MultiReader(&header, bytes.NewReader(binary)))
	if err == nil && strings.TrimSpace(string(out)) == "installed" {
		return nil
	}
	// A failed installer returns a structured report even with a nonzero exit.
	var report serviceReport
	if len(out) < 4096 && json.Unmarshal(out, &report) == nil {
		if failure := report.failure(ports); failure != nil {
			return failure
		}
	}
	return serviceSSHError(ctx, "运行安装程序（需要 root 或 sudo -n）", err)
}

func serviceSSHError(ctx context.Context, step string, err error) error {
	reason := "未收到有效的安装结果，请重新扫描核对"
	var exit interface{ ExitStatus() int }
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		reason = "SSH 操作超时，请重新扫描核对"
	case errors.Is(ctx.Err(), context.Canceled):
		reason = "SSH 操作中断，请重新扫描核对"
	case errors.As(err, &exit):
		reason = fmt.Sprintf("SSH 远程命令退出码 %d，请检查 Python 3 和执行权限", exit.ExitStatus())
	case err != nil:
		reason = "SSH 连接或传输失败，请检查地址、身份和网络"
	}
	return fmt.Errorf("%s失败\n错误日志 · %s", step, reason)
}

// Task errors are persisted. Only render known fields and fixed messages,
// never arbitrary journal lines, exception text or SSH output.
type serviceReport struct {
	Step, Result                     string
	Exit, Errno                      int
	ExecMainStatus                   *int
	Conflict, Removed, CleanupFailed bool
	Restore                          struct {
		Status string
		nicFailure
	}
}

func (r serviceReport) failure(ports []nicTarget) error {
	step := map[string]string{
		"availability": "服务状态或架构已变化，请重新扫描",
		"permission":   "安装需要 root 或免交互 sudo 权限",
		"header":       "校验安装清单与节点架构",
		"digest":       "校验 GoRoCE 程序 SHA-256",
		"config_dir":   "创建并检查 /etc/goroce 的属主和权限",
		"program_dir":  "创建并检查 /usr/local/libexec 的属主和权限",
		"program":      "/usr/local/libexec/goroce",
		"config":       "/etc/goroce/lossless.json",
		"unit":         "/etc/systemd/system/goroce.service",
		"reload":       "systemctl daemon-reload",
		"enable":       "systemctl enable --now goroce.service",
	}[r.Step]
	if step == "" {
		return nil
	}
	summary := "goroce.service 安装失败"
	if r.Conflict {
		summary += "，目标文件已存在，未覆盖"
	} else if r.CleanupFailed {
		summary += "，清理未完成，请核对服务和安装文件"
	} else if r.Removed {
		summary += "，已清理本次新建的文件"
	}
	if r.Errno != 0 {
		step += fmt.Sprintf(" · errno=%d", r.Errno) + map[int]string{
			2: " 文件或目录不存在", 13: " 权限不足", 28: " 磁盘空间不足", 30: " 只读文件系统",
		}[r.Errno]
	}
	if r.Exit != 0 {
		step += fmt.Sprintf(" · exit=%d", r.Exit)
	}
	log := []string{"错误日志 · " + step}
	if r.Step == "enable" {
		if slices.Contains([]string{"exit-code", "timeout", "signal", "core-dump", "resources", "start-limit-hit", "protocol"}, r.Result) {
			line := "systemd · Result=" + r.Result
			if r.ExecMainStatus != nil {
				line += fmt.Sprintf(" ExecMainStatus=%d", *r.ExecMainStatus)
			}
			log = append(log, line)
		}
		f := r.Restore
		if slices.Contains([]string{"preflight", "rolled_back", "unknown"}, f.Status) &&
			f.Port > 0 && f.Port <= len(ports) && nicStages[f.Stage] != "" {
			summary += "\n" + f.err(f.Status, ports).Error()
			line := fmt.Sprintf("goroce.service · Status=%s Port=%d Stage=%s", f.Status, f.Port, f.Stage)
			if slices.Contains([]string{"compare", "stale", "write", "verify"}, f.Phase) {
				line += " Phase=" + f.Phase
			}
			if slices.Contains([]string{"missing", "denied", "timeout", "command", "io", "invalid"}, f.Reason) {
				line += " Reason=" + f.Reason
			}
			log = append(log, line)
		} else {
			log = append(log, "未取得本次无损配置检查结果，可在节点查看 journalctl -u goroce.service -b")
		}
	}
	return errors.New(summary + "\n" + strings.Join(log, "\n"))
}
