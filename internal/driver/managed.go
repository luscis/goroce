package driver

import (
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"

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
func Managed(target, address, user string, host ssh.PublicKey, controller ssh.Signer, installed bool) Driver {
	mode := "linux-inventory"
	if installed {
		mode = "linux-managed"
	}
	return sshDevice(mode, target, address, &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(controller)},
		// OpenSSH may offer several keys. Negotiate the one enrolled
		// by Join before checking the exact public key.
		HostKeyAlgorithms: []string{host.Type()},
		HostKeyCallback:   ssh.FixedHostKey(host),
	})
}

func sshDevice(mode, target, address string, config *ssh.ClientConfig) device {
	return device{mode: mode, target: target, address: address, config: config, ssh: func(ctx context.Context, _, command string) ([]byte, error) {
		return runCommand(ctx, address, config, command)
	}}
}

func runCommand(ctx context.Context, address string, config *ssh.ClientConfig, command string) ([]byte, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c, ch, req, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		return nil, err
	}
	client := ssh.NewClient(c, ch, req)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = session.Start(command); err != nil {
		return nil, err
	}
	const limit = 8 << 20
	b, err := io.ReadAll(io.LimitReader(stdout, limit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("SSH output exceeds 8 MiB")
	}
	return b, session.Wait()
}
