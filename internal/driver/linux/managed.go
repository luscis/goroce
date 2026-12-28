package linux

import (
	"context"
	"io"
	"os/exec"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

// Collect runs only the embedded inventory on the node. No command or
// arguments supplied by the SSH peer are evaluated.
func Collect(ctx context.Context, out io.Writer) error {
	cmd := exec.CommandContext(ctx, "python3", "-c", linuxHardware+"\n"+linuxInventory)
	cmd.Stdout = out
	return cmd.Run()
}

// Managed uses the host key bound at enrollment and never tries ambient
// SSH credentials, agent forwarding, or the controller's ssh_config.
func Managed(target, address, user string, host ssh.PublicKey, controller ssh.Signer, installed bool) model.Driver {
	d := transport.NewShell(target, address, &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(controller)},
		// OpenSSH may offer several keys. Negotiate the one enrolled
		// by Join before checking the exact public key.
		HostKeyAlgorithms: []string{host.Type()},
		HostKeyCallback:   ssh.FixedHostKey(host),
	})
	return device{shell: d, installed: installed}
}
