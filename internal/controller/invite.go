package controller

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/cli"
)

type nodeSpec struct {
	ID           int64 `json:",omitempty"`
	Name, Target string
}

func Invite(fs *flag.FlagSet, args []string) error {
	local := cli.LocalFlags(fs)
	name := fs.String("name", "", "Device label such as NODE-001 (default node hostname)")
	target := fs.String("target", "", "Management hostname or IP with optional SSH port")
	file := fs.String("file", "", "JSON file containing an array of Name and Target entries")
	out := fs.String("out", "", "Output path (default <node>.py or goroce-nodes.zip)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var nodes []nodeSpec
	if *file != "" {
		if *target != "" || *name != "" {
			return fmt.Errorf("use -file or -target")
		}
		data, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &nodes) != nil || len(nodes) == 0 {
			return fmt.Errorf("expected a non-empty JSON array of Name and Target")
		}
	} else {
		if *target == "" {
			return fmt.Errorf("specify -target or -file")
		}
		nodes = []nodeSpec{{Name: *name, Target: *target}}
	}
	suffix := ".zip"
	defaultName := "goroce-nodes.zip"
	if len(nodes) == 1 {
		if nodes[0].Name != "" && !usableHostname(nodes[0].Name) {
			return fmt.Errorf("invalid device label")
		}
		suffix = ".py"
		defaultName = nodes[0].Name + suffix
		if nodes[0].Name == "" {
			defaultName = "join.py"
		}
	}
	if *out == "" {
		*out = defaultName
	}
	if filepath.Ext(*out) != suffix {
		return fmt.Errorf("output must end in %s", suffix)
	}
	client, err := local.Client(45 * time.Second)
	if err != nil {
		return err
	}
	data, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	req, err := client.Request(http.MethodPost, "/join-scripts", data)
	if err != nil {
		return err
	}
	var addr string
	err = cli.WritePrivate(*out, func(f *os.File) error {
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/octet-stream" {
			return cliResponseError(res)
		}
		addr = res.Header.Get("X-GoRoCE-Join")
		if _, err = io.Copy(f, res.Body); err != nil {
			return err
		}
		if len(nodes) == 1 {
			return f.Chmod(0700)
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s - nodes: %d - %s - single use, expires in 1 hour\n", *out, len(nodes), addr)
	if strings.HasPrefix(addr, "127.") || strings.HasPrefix(addr, "[::1]") {
		fmt.Println("Loopback only. Set -https-addr or -join-addr on the controller and reissue for remote nodes.")
	}
	if len(nodes) == 1 {
		fmt.Printf("Run as the collection user on the node: python3 ./%s\n", filepath.Base(*out))
	} else {
		fmt.Println("Extract the archive and distribute one script per node. Run python3 ./NODE.py on each node.")
	}
	return nil
}
