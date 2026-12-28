package controller

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Keep the manifest and the bytes immutable for the lifetime of a registration
// server. A file replaced during a rollout cannot change an in-flight download.
type nodeBinary struct {
	data   []byte
	digest string
}

func nodeBinaries(dir string) (map[string]nodeBinary, error) {
	bins := map[string]nodeBinary{}
	for _, arch := range []string{"amd64", "arm64"} {
		path := filepath.Join(dir, "goroce-linux-"+arch)
		if dir == "" {
			if runtime.GOOS != "linux" || runtime.GOARCH != arch {
				continue
			}
			path = "/proc/self/exe"
		}
		data, err := os.ReadFile(path)
		if dir != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		meta, err := buildinfo.Read(bytes.NewReader(data))
		if err != nil || meta.Path != "github.com/luscis/goroce/cmd/goroce" {
			return nil, fmt.Errorf("%s is not a GoRoCE executable", path)
		}
		settings := map[string]string{}
		for _, s := range meta.Settings {
			settings[s.Key] = s.Value
		}
		if settings["GOOS"] != "linux" || settings["GOARCH"] != arch {
			return nil, fmt.Errorf("%s must target linux/%s", path, arch)
		}
		bins[arch] = nodeBinary{data, fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	if dir != "" && len(bins) == 0 {
		return nil, fmt.Errorf("no goroce-linux-amd64 or goroce-linux-arm64 in %s", dir)
	}
	return bins, nil
}

func (i inventory) downloadNode(w http.ResponseWriter, r *http.Request) {
	hash, ok := invitationHash(w, r)
	if !ok {
		return
	}
	// Never hold the single SQLite connection while serving a large binary.
	var arch string
	err := i.db.QueryRowContext(r.Context(), `SELECT j.arch FROM join_reports j
 JOIN invitations i ON j.hash=i.hash WHERE i.hash=? AND i.expires>?`, hash, time.Now().Unix()).Scan(&arch)
	if err != nil {
		http.Error(w, "Run the Join preflight with a valid invitation before downloading.", 401)
		return
	}
	bin, ok := i.bins[arch]
	if !ok {
		http.Error(w, "The node binary is unavailable on the controller. Check -node-bin-dir.", 503)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(bin.data)))
	w.Write(bin.data)
}
