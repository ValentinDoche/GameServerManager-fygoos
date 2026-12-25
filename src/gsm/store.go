package gsm

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

// Record is what this side keeps of a server: how people see it. What it runs
// and its limits are in the registry of the broker.
type Record struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner int64  `json:"owner_uid"` // FygoOS user who made it, -1 when not known
	// Grants gives rights to other users, by their FygoOS uid. Not in the UI yet.
	Grants map[int64][]Right `json:"grants,omitempty"`
	Ready  string            `json:"ready,omitempty"` // container that said it was ready
}

const maxAudit = 1 << 20

// Audit writes who did what, and when, one JSON object per line. The file has a
// bounded size: when it is full it becomes audit.log.1.
type Audit struct {
	path string
	mu   sync.Mutex
}

type auditLine struct {
	Time   time.Time `json:"time"`
	UID    int64     `json:"uid"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Server string    `json:"server,omitempty"`
	Result wire.Code `json:"result"` // ok, or the code of the failure
}

func NewAudit(dir string) *Audit { return &Audit{path: filepath.Join(dir, "audit.log")} }

func (a *Audit) Add(u User, action, server string, err error) {
	l := auditLine{time.Now().UTC(), u.UID, u.Name, action, server, "ok"}
	if err != nil {
		l.Result = wire.CodeOf(err)
	}
	b, merr := json.Marshal(l)
	if merr == nil {
		merr = a.write(append(b, '\n'))
	}
	if merr != nil {
		log.Printf("audit: %v (%s)", merr, b)
	}
}

func (a *Audit) write(b []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if fi, err := os.Stat(a.path); err == nil && fi.Size()+int64(len(b)) > maxAudit {
		if err := os.Rename(a.path, a.path+".1"); err != nil {
			return err
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
