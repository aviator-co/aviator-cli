package drafts

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"emperror.dev/errors"
)

// Moment is what led to a draft: the work itself, or one of our prompts.
type Moment string

const (
	DuringWork  Moment = "during_work"
	AfterCommit Moment = "after_commit"
	BeforePR    Moment = "before_pr"
	// Unknown is for agents that don't tell their commands which session
	// they're in, so a prompt can't be tied to what followed it.
	Unknown Moment = "unknown"
	// Imported is for drafts brought in from another tool.
	Imported Moment = "imported"
)

// Moments lists every moment in the order stats shows them.
var Moments = []Moment{DuringWork, AfterCommit, BeforePR, Unknown, Imported}

// promptWindow is how long after a prompt a new draft counts as its result.
const promptWindow = 3 * time.Minute

type prompt struct {
	Moment Moment    `json:"moment"`
	At     time.Time `json:"at"`
}

func promptPath(session string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prompts", fileKey(session, session)+".json"), nil
}

// Prompted notes that an agent session was just asked to record decisions.
func Prompted(session string, m Moment) error {
	path, err := promptPath(session)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(prompt{Moment: m, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// CurrentMoment is the moment a draft recorded now belongs to.
func CurrentMoment(session string) Moment {
	if session == "" {
		return Unknown
	}
	path, err := promptPath(session)
	if err != nil {
		return Unknown
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DuringWork
	}
	var p prompt
	if json.Unmarshal(data, &p) == nil && time.Since(p.At) < promptWindow {
		return p.Moment
	}
	return DuringWork
}

// Count is what became of the drafts recorded at one moment.
type Count struct {
	Recorded int `json:"recorded"`
	Posted   int `json:"posted"`
	Waiting  int `json:"waiting"`
	Removed  int `json:"removed"`
}

// Stats counts the drafts recorded since a time, over every repository and
// branch on this machine.
func Stats(since time.Time) (map[Moment]Count, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	counts := map[Moment]Count{}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case entry.IsDir() && entry.Name() == "prompts":
			return filepath.SkipDir
		case entry.IsDir() || !strings.HasSuffix(path, ".json"):
			return nil
		}
		list, err := readFile(path)
		if err != nil {
			return err
		}
		for _, d := range list.Drafts {
			if d.CreatedAt.Before(since) {
				continue
			}
			m := d.Moment
			if m == "" {
				m = Unknown
			}
			c := counts[m]
			c.Recorded++
			switch {
			case d.RemovedAt != nil:
				c.Removed++
			case d.Posted != nil:
				c.Posted++
			default:
				c.Waiting++
			}
			counts[m] = c
		}
		return nil
	})
	return counts, err
}
