package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type nodeSpec struct {
	ID           int64 `json:",omitempty"`
	Name, Target string
}

func invite(fs *flag.FlagSet, args []string) error {
	tokenFile := fs.String("token-file", "", "Controller API token file")
	port := fs.Int("port", 8080, "Local controller API port")
	name := fs.String("name", "", "Node name (default management host)")
	target := fs.String("target", "", "Management hostname or IP with optional SSH port")
	file := fs.String("file", "", "JSON file containing an array of Name and Target entries")
	out := fs.String("out", "", "Output path (default <node>.sh or goroce-nodes.zip)")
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
		if *name == "" {
			*name, _, _ = strings.Cut(*target, ":")
		}
		nodes = []nodeSpec{{Name: *name, Target: *target}}
	}
	suffix := ".zip"
	defaultName := "goroce-nodes.zip"
	if len(nodes) == 1 {
		if !nodeName.MatchString(nodes[0].Name) {
			return fmt.Errorf("invalid node name")
		}
		suffix = ".sh"
		defaultName = nodes[0].Name + suffix
	}
	if *out == "" {
		*out = defaultName
	}
	if filepath.Ext(*out) != suffix {
		return fmt.Errorf("output must end in %s", suffix)
	}
	token, err := deviceToken(*tokenFile, *port, false)
	if err != nil {
		return err
	}
	data, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/v1/join-scripts", *port), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GoRoCE-Client", "cli")
	req.Header.Set("Content-Type", "application/json")
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			f.Close()
			os.Remove(*out)
		}
	}()
	client := http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/octet-stream" {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%s %s", res.Status, msg)
	}
	if _, err = io.Copy(f, res.Body); err != nil {
		return err
	}
	if len(nodes) == 1 {
		if err = f.Chmod(0700); err != nil {
			return err
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	complete = true
	addr := res.Header.Get("X-GoRoCE-Join")
	fmt.Printf("%s · %d 台 · %s · 单次有效，1 小时内使用\n", *out, len(nodes), addr)
	if strings.HasPrefix(addr, "127.") || strings.HasPrefix(addr, "[::1]") {
		fmt.Println("仅本机可达。远程节点请设置 serve -join-addr 并重新签发。")
	}
	if len(nodes) == 1 {
		fmt.Printf("在目标节点以采集账号执行 sh ./%s\n", filepath.Base(*out))
	} else {
		fmt.Println("解压后将对应脚本发到各节点，执行 sh ./节点名.sh")
	}
	return nil
}
