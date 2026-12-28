package controller

import (
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Enroll and invite share endpoints with the localized console. Keep the
// terminal output in English, including responses from older controllers.
var cliMessages = strings.NewReplacer(
	serverLabelError, "Use NODE-001 or NODE-15-3, or leave the label blank to use the hostname.",
	switchLabelError, "Use LEAF-A0, SPINE-B0 or CORE-15-3, or leave the label blank to use the hostname.",
	"令牌缺失、无效、过期或已撤销", "Missing, invalid, expired or revoked token.",
	"令牌没有此操作的权限", "The token does not grant this permission.",
	"无法验证令牌", "Could not verify the token.",
	"无效的请求内容", "Invalid request body.",
	"数据库不可用", "Database unavailable.",
	"请先通过 -node-bin-dir 配置 Linux 节点程序", "Set -node-bin-dir to the Linux node binaries directory.",
	"请指定 1–2048 个节点", "Specify between 1 and 2048 nodes.",
	"节点名称或管理地址无效或重复", "Invalid or duplicate node name or address.",
	"签发失败", "Could not issue the Join script.",
	" 已托管或设备信息不匹配，请刷新清单", " is already managed or does not match the inventory. Refresh the device list.",
	" 设备信息不匹配，请刷新清单", " does not match the inventory. Refresh the device list.",
	"设备正在变更，请稍后重试", "A device change is in progress. Retry later.",
	"无效的 SSH 驱动或凭据", "Invalid SSH driver or credential.",
	"请填写有效的管理地址和 SSH 端口", "Invalid management address or SSH port.",
	"请填写有效节点名和管理地址", "Invalid node name or management address.",
	"请选择 SSH 凭据", "Select an SSH credential.",
	"凭据不可用，请检查凭据和控制器密钥", "Check the SSH credential and controller key.",
	"SSH 主机密钥未受信任，请核对 known_hosts", "Untrusted SSH host key. Check the controller's known_hosts file.",
	"连接或采集失败，请检查地址、SSH 认证和只读命令权限", "Check the address, SSH authentication and permissions for read-only commands.",
	"采集失败，已保留上次快照 · ", "Collection failed. Kept the previous snapshot. ",
	"服务器管理地址已录入", "Server management address already in use.",
	"设备名称或接入目标冲突", "Device name or target conflict.",
	"无法保存设备凭据或规划", "Could not save device credentials or plan.",
	"找不到设备", "Device not found.",
	"请先在节点执行 Join 脚本，完成托管后自动扫描", "Run the Join script on the node before scanning.",
	"每台服务器最多规划 256 个接口和 256 条接线", "Plan at most 256 interfaces and 256 cables per server.",
	"规划网卡名称无效或重复，或 RDMA 设备名无效", "Invalid or duplicate NIC name or invalid RDMA device name.",
	" 的 MAC 地址无效", " has an invalid MAC address.",
	" 的 PCI 地址无效，请使用 0000:01:00.0 格式", " has an invalid PCI address. Use the format 0000:01:00.0.",
	"请完整填写本端网卡、对端设备和端口，每个物理端口只能规划一条接线", "Specify both endpoints and use each physical port only once.",
	"接线引用了未规划的网卡 ", "Cable references an unplanned NIC ",
	"仅新增服务器时可附带规划，修改已有规划请使用设备规划接口", "Only new servers accept an inline plan. Use the device plan API for updates.",
	"请提供设备版本和规划", "Supply the device revision and plan.",
	"无法保存节点规划", "Could not save the node plan.",
	"服务器或扫描结果已更新，请刷新后重新核对", "Server or scan results changed. Refresh and review the plan.",
	"请逐个核对并确认要修订的网卡和接线", "Review and confirm each NIC and cable change.",
)

func cliResponseError(r *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
	return fmt.Errorf("%s %s", r.Status, cliMessages.Replace(strings.TrimSpace(string(body))))
}
