package controller

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/yeka/zip"
)

const credentialExportPermission = "credential_export"

// Export-only tokens need the selection list, not device bindings or host keys.
func (i inventory) exportChoices(w http.ResponseWriter, r *http.Request) {
	type choice struct {
		ID               int64
		Name, User, Kind string
	}
	fail := func() { http.Error(w, errCredential.Error(), http.StatusInternalServerError) }
	rows, err := i.db.QueryContext(r.Context(), "SELECT id,name,username,kind FROM ssh_credentials ORDER BY name")
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	items := []choice{}
	for rows.Next() {
		var c choice
		if err := rows.Scan(&c.ID, &c.Name, &c.User, &c.Kind); err != nil {
			fail()
			return
		}
		c.Kind = credentialKind(c.Kind)
		items = append(items, c)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	json.NewEncoder(w).Encode(items)
}

type credentialExport struct {
	IDs        []int64
	Token      string
	Passphrase string
}

func (i inventory) exportCredentials(s *sessions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := r.Context().Value(identityKey{}).(identity)
		if who.key == ([32]byte{}) {
			http.Error(w, "请先使用有下载凭据权限的令牌登录", http.StatusForbidden)
			return
		}
		var in credentialExport
		if !readInput(w, r, &in) {
			return
		}
		if !s.confirmToken(who, in.Token) {
			http.Error(w, "登录令牌验证失败，连续失败 5 次后请等待 1 分钟", http.StatusForbidden)
			return
		}
		if utf8.RuneCountInString(strings.TrimSpace(in.Passphrase)) < 6 || strings.TrimSpace(in.Passphrase) == in.Token {
			http.Error(w, "文件口令至少需要 6 个字符，且不能使用登录令牌", http.StatusBadRequest)
			return
		}
		seen := make(map[int64]bool, len(in.IDs))
		for _, id := range in.IDs {
			if id <= 0 || seen[id] {
				http.Error(w, "凭据编号无效或重复", http.StatusBadRequest)
				return
			}
			seen[id] = true
		}
		if len(seen) == 0 {
			http.Error(w, "请至少选择一条凭据", http.StatusBadRequest)
			return
		}
		auditEntry(r).Target = fmt.Sprintf("CSV × %d", len(in.IDs))
		tx, err := i.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			http.Error(w, "无法生成加密备份", http.StatusInternalServerError)
			return
		}
		// Finish the archive before starting the response. A stale selection
		// or an unreadable entry must never result in a partial backup.
		defer tx.Rollback()
		data, err := i.credentialArchive(tx, in.IDs, in.Passphrase)
		if err != nil {
			http.Error(w, "无法导出所选凭据，请刷新列表并检查控制器密钥", http.StatusConflict)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "无法生成加密备份", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="goroce-credentials.zip"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(data)
	}
}

func (i inventory) credentialArchive(tx *sql.Tx, ids []int64, passphrase string) ([]byte, error) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	entry, err := archive.Encrypt("credentials.csv", passphrase, zip.AES256Encryption)
	if err != nil {
		return nil, err
	}
	if _, err = entry.Write([]byte("\xef\xbb\xbf")); err != nil {
		return nil, err
	}
	out := csv.NewWriter(entry)
	fields := []string{"Name", "User", "Kind", "Secret", "EscapedFields"}
	if err = out.Write(fields); err != nil {
		return nil, err
	}
	for _, id := range ids {
		c, err := i.readCredential(tx, id)
		if err != nil {
			return nil, err
		}
		switch c.Kind {
		case "controller":
			c.Secret = "" // A reference to the controller key is metadata only.
		case "key", "password":
		default:
			return nil, errCredential
		}
		row := []string{c.Name, c.User, c.Kind, c.Secret, ""}
		// Quoting alone does not stop a spreadsheet evaluating a formula.
		// Record exactly which cells have a synthetic leading apostrophe.
		var escaped []string
		for j, value := range row[:4] {
			if j == 3 && c.Kind == "key" && strings.HasPrefix(value, "-----BEGIN ") {
				continue
			}
			trimmed := strings.TrimSpace(value)
			if strings.IndexAny(trimmed, "=+-@＝＋－＠") == 0 || strings.IndexAny(value, "\t\r\n") == 0 {
				row[j] = "'" + value
				escaped = append(escaped, fields[j])
			}
		}
		row[4] = strings.Join(escaped, ",")
		if err = out.Write(row); err != nil {
			return nil, err
		}
	}
	out.Flush()
	if err = out.Error(); err != nil {
		return nil, err
	}
	if err = archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
