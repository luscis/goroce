package controller

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// Persist outcomes, never credentials or requests. Interrupted writes are
// ambiguous and must not be replayed automatically after a restart.
const taskSchema = `
CREATE TABLE IF NOT EXISTS config_tasks(
 id INTEGER PRIMARY KEY AUTOINCREMENT, owner INTEGER NOT NULL, actor TEXT NOT NULL,
 action TEXT NOT NULL, target TEXT NOT NULL, state TEXT NOT NULL, error TEXT NOT NULL DEFAULT '',
 created INTEGER NOT NULL, started INTEGER NOT NULL DEFAULT 0, finished INTEGER NOT NULL DEFAULT 0,
 result TEXT);
UPDATE config_tasks SET state='interrupted',finished=unixepoch(),error='服务重启，任务未完成，请重新回读核对'
 WHERE state IN ('queued','running','checking');`

type configTask struct {
	ID, Created, Started, Finished      int64
	Actor, Action, Target, State, Error string
	Result                              json.RawMessage `json:",omitempty"`
}

type taskQueue struct {
	db   *sql.DB
	lock *sync.RWMutex
	mu   sync.Mutex
	jobs []func()
}

type taskRun struct {
	id       int64
	queue    *taskQueue
	checking bool
}

type taskKey struct{}

func runningTask(r *http.Request) *taskRun {
	t, _ := r.Context().Value(taskKey{}).(*taskRun)
	return t
}

func beginCheck(r *http.Request) {
	if t := runningTask(r); t != nil {
		t.checking = true
		if _, err := t.queue.db.Exec("UPDATE config_tasks SET state='checking' WHERE id=?", t.id); err != nil {
			log.Printf("task %d: could not record check: %v", t.id, err)
		}
	}
}

// The caller already validated the typed input, permissions and saved
// revision. Repeat those checks under the write lock when the job starts.
func (i inventory) submit(w http.ResponseWriter, r *http.Request, input any, execute http.HandlerFunc) {
	q := i.tasks
	who := r.Context().Value(identityKey{}).(identity)
	who.key = [32]byte{} // Keep only the token digest in memory to detect rotation.
	op := *auditEntry(r)
	task := configTask{Actor: op.Actor, Action: op.Action, Target: op.Target, Created: time.Now().Unix(), State: "queued"}
	body, err := json.Marshal(input)
	if err != nil {
		http.Error(w, "无效任务参数", 400)
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) >= 64 {
		http.Error(w, "任务队列已满，请稍后重试", 429)
		return
	}
	rawID := r.PathValue("id")
	if rawID == "" {
		rawID = r.URL.Query().Get("id")
	}
	deviceID, _ := strconv.ParseInt(rawID, 10, 64)
	err = q.db.QueryRow(`INSERT INTO config_tasks(device_id,owner,actor,action,target,created,state) VALUES(?,?,?,?,?,?,?) RETURNING id`, deviceID, who.tokenID, task.Actor, task.Action, task.Target, task.Created, task.State).Scan(&task.ID)
	if err != nil {
		http.Error(w, "无法创建配置任务", 500)
		return
	}
	// Copy only routing information. Neither browser cookies nor authorization
	// headers are needed to run the job.
	route := *r.URL
	job := &http.Request{Method: r.Method, URL: &route, Pattern: r.Pattern, Body: io.NopCloser(bytes.NewReader(body))}
	job.SetPathValue("id", r.PathValue("id"))
	q.jobs = append(q.jobs, func() { i.executeTask(task.ID, who, op, job, execute) })
	if len(q.jobs) == 1 {
		go q.drain()
	}
	auditEntry(r).Target = fmt.Sprintf("%s · Task #%d", op.Target, task.ID)
	w.Header().Set("Location", fmt.Sprintf("/api/v1/tasks/%d", task.ID))
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(task)
}

func (q *taskQueue) drain() {
	for {
		q.mu.Lock()
		next := q.jobs[0]
		q.mu.Unlock()
		next()
		q.mu.Lock()
		q.jobs[0] = nil
		q.jobs = q.jobs[1:]
		done := len(q.jobs) == 0
		q.mu.Unlock()
		if done {
			return
		}
	}
}

type taskResponse struct {
	bytes.Buffer
	header http.Header
	code   int
}

func (w *taskResponse) Header() http.Header  { return w.header }
func (w *taskResponse) WriteHeader(code int) { w.code = code }

func (i inventory) executeTask(id int64, who identity, op operation, job *http.Request, execute http.HandlerFunc) {
	q := i.tasks
	t := &taskRun{id: id, queue: q}
	out := &taskResponse{header: make(http.Header), code: 200}
	defer func() {
		state, msg := "succeeded", ""
		var result any
		if recover() != nil || out.code == 200 && (!json.Valid(out.Bytes()) || !t.checking) {
			out.code = 500
			msg = "任务异常中断，请回读设备核对"
		} else if out.code != 200 {
			msg = strings.TrimSpace(out.String())
		} else {
			result = out.String()
		}
		if out.code != 200 {
			state = "failed"
			if t.checking {
				state = "check_failed"
			}
		}
		now := time.Now().Unix()
		if _, err := q.db.Exec("UPDATE config_tasks SET state=?,error=?,result=?,finished=? WHERE id=?", state, msg, result, now, id); err != nil {
			log.Printf("task %d: could not record outcome: %v", id, err)
		}
		if _, err := q.db.Exec("INSERT INTO operations(at,actor,action,target,status,source,channel) VALUES(?,?,?,?,?,?,?)", now, op.Actor, op.Action, fmt.Sprintf("%s · Task #%d", op.Target, id), out.code, op.Source, op.Channel); err != nil {
			log.Printf("task %d: could not record operation: %v", id, err)
		}
	}()
	q.lock.Lock()
	defer q.lock.Unlock()
	if i.syncer != nil && !strings.Contains(job.Pattern, "/ports/") {
		i.syncer.gate.Lock()
		defer i.syncer.gate.Unlock()
	}
	if _, err := q.db.Exec("UPDATE config_tasks SET state='running',started=unixepoch() WHERE id=?", id); err != nil {
		http.Error(out, "无法开始任务", 500)
		return
	}
	if who.Expires <= time.Now().Unix() {
		http.Error(out, "提交者授权已过期，请重新确认", 403)
		return
	}
	if who.tokenID == 0 {
		digest, expiry := i.admin.read()
		if who.digest != digest || expiry <= time.Now().Unix() {
			http.Error(out, "提交者授权已变化，请重新确认", 403)
			return
		}
	} else {
		var permissions, scope string
		err := q.db.QueryRow("SELECT permissions,device_scope FROM access_tokens WHERE id=? AND digest=? AND revoked=0 AND expires>unixepoch()", who.tokenID, who.digest[:]).Scan(&permissions, &scope)
		if err != nil || permissions != strings.Join(who.Permissions, ",") || scope != who.DeviceScope.encode() || who.DeviceScope != nil && !who.DeviceScope.permits(q.db, job) {
			http.Error(out, "提交者权限已变化，请重新确认", 403)
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, identityKey{}, who)
	ctx = context.WithValue(ctx, operationKey{}, &op)
	ctx = context.WithValue(ctx, taskKey{}, t)
	execute(out, job.WithContext(ctx))
}

func (q *taskQueue) list(w http.ResponseWriter, r *http.Request) {
	who := r.Context().Value(identityKey{}).(identity)
	query := "SELECT id,actor,action,target,state,error,created,started,finished,"
	detail := r.PathValue("id") != ""
	if detail {
		query += "result"
	} else {
		query += "NULL"
	}
	query += " FROM config_tasks WHERE 1=1"
	var args []any
	if !permitted(r, "audit") {
		query += " AND owner=?"
		args = append(args, who.tokenID)
	}
	if scope := who.DeviceScope; scope != nil {
		query += " AND device_id IN (SELECT id FROM devices WHERE "
		if scope.Kind != "" {
			query += "(driver=?)=? AND "
			args = append(args, driver.LinuxSSH, scope.Kind == "server")
		}
		query += `(id IN (SELECT value FROM json_each(?, '$.IDs'))
		 OR EXISTS (SELECT 1 FROM json_each(permission_labels) WHERE value IN (SELECT value FROM json_each(?, '$.PermissionLabels')))))`
		raw := scope.encode()
		args = append(args, raw, raw)
	}
	if detail {
		query += " AND id=?"
		args = append(args, r.PathValue("id"))
	} else if b := r.URL.Query().Get("before"); b != "" {
		id, err := strconv.ParseInt(b, 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "无效任务编号", 400)
			return
		}
		query += " AND id<?"
		args = append(args, id)
	}
	rows, err := q.db.QueryContext(r.Context(), query+" ORDER BY id DESC LIMIT 26", args...)
	fail := func() { http.Error(w, "读取任务失败", 500) }
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	page := struct {
		Items  []configTask
		Before int64
	}{Items: []configTask{}}
	for rows.Next() {
		var t configTask
		var data []byte
		if err = rows.Scan(&t.ID, &t.Actor, &t.Action, &t.Target, &t.State, &t.Error, &t.Created, &t.Started, &t.Finished, &data); err != nil {
			fail()
			return
		}
		if len(page.Items) == 25 {
			page.Before = page.Items[24].ID
			break
		}
		t.Result = data
		page.Items = append(page.Items, t)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	if detail {
		if len(page.Items) == 0 {
			http.Error(w, "任务不存在", 404)
			return
		}
		json.NewEncoder(w).Encode(page.Items[0])
		return
	}
	json.NewEncoder(w).Encode(page)
}
