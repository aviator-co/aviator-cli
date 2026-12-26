// Package drafts keeps the decisions made on a branch on this machine until
// the user picks which ones to post to its review.
package drafts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/gofrs/flock"
)

const lockWait = 30 * time.Second

// Comment is one entry in a draft's thread.
type Comment struct {
	Author api.DecisionAuthor `json:"author"`
	Body   string             `json:"body"`
}

// Posted is where a draft landed. Comments is how many of its comments are
// already there.
type Posted struct {
	Review   int       `json:"review"`
	ID       int       `json:"id"`
	At       time.Time `json:"at"`
	Comments int       `json:"comments"`
}

// Draft is one decision. Number never changes or gets reused on its branch.
type Draft struct {
	Number     int                 `json:"number"`
	Type       string              `json:"type"`
	Title      string              `json:"title"`
	Summary    string              `json:"summary,omitempty"`
	Outcome    string              `json:"outcome,omitempty"`
	Resolution string              `json:"resolution,omitempty"`
	Anchor     *api.DecisionAnchor `json:"anchor,omitempty"`
	Author     api.DecisionAuthor  `json:"author"`
	Comments   []Comment           `json:"comments,omitempty"`
	CreatedAt  time.Time           `json:"created_at"`
	Moment     Moment              `json:"moment,omitempty"`
	RemovedAt  *time.Time          `json:"removed_at,omitempty"`
	Posted     *Posted             `json:"posted,omitempty"`
	// Changed names the fields edited since the draft was posted.
	Changed []string `json:"changed,omitempty"`
	// SendingTo is the review of a submit whose result never arrived.
	SendingTo int `json:"sending_to,omitempty"`
}

// Unposted reports whether the draft has anything its review doesn't.
func (d *Draft) Unposted() bool {
	return d.Posted == nil || len(d.Changed) > 0 || len(d.Comments) > d.Posted.Comments
}

// MarkChanged records an edit to a posted draft, so submit sends only that.
func (d *Draft) MarkChanged(field string) {
	if d.Posted != nil && !slices.Contains(d.Changed, field) {
		d.Changed = append(d.Changed, field)
	}
}

// List is every draft recorded on one branch, removed ones included.
type List struct {
	Repo   string  `json:"repo"`
	Branch string  `json:"branch"`
	Next   int     `json:"next"`
	Drafts []Draft `json:"drafts"`
}

// Add appends d under the next number.
func (l *List) Add(d Draft) *Draft {
	l.Next = max(l.Next, 1)
	d.Number = l.Next
	l.Next++
	l.Drafts = append(l.Drafts, d)
	return &l.Drafts[len(l.Drafts)-1]
}

// Find returns the draft with this number, unless it was removed.
func (l *List) Find(number int) (*Draft, error) {
	for i := range l.Drafts {
		if d := &l.Drafts[i]; d.Number == number && d.RemovedAt == nil {
			return d, nil
		}
	}
	return nil, errors.Errorf("no draft %d on %s", number, l.Branch)
}

// Live returns the drafts that weren't removed.
func (l *List) Live() []Draft {
	live := []Draft{}
	for _, d := range l.Drafts {
		if d.RemovedAt == nil {
			live = append(live, d)
		}
	}
	return live
}

// Branch identifies a list: a repository, whichever worktree it's seen from,
// and a branch in it.
type Branch struct {
	Repo string
	Name string
}

// BranchAt returns the branch checked out at dir. A detached HEAD gets a list
// of its own per worktree.
func BranchAt(ctx context.Context, dir string) (Branch, error) {
	repo, err := git.CommonDir(ctx, dir)
	if err != nil {
		return Branch{}, err
	}
	name := git.CurrentBranch(ctx, dir)
	if name == "" {
		root, err := git.WorktreeRoot(ctx, dir)
		if err != nil {
			return Branch{}, err
		}
		name = "detached HEAD in " + root
	}
	return Branch{Repo: repo, Name: name}, nil
}

// Dir is where every list is stored.
func Dir() (string, error) {
	if home := os.Getenv("AVIATOR_HOME"); home != "" {
		return filepath.Join(home, "decision-drafts"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.Wrap(err, "could not find the home directory")
	}
	return filepath.Join(home, ".aviator", "decision-drafts"), nil
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func fileKey(s, label string) string {
	sum := sha256.Sum256([]byte(s))
	label = unsafeChars.ReplaceAllString(label, "-")
	return label[:min(len(label), 60)] + "-" + hex.EncodeToString(sum[:6])
}

func (b Branch) path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileKey(b.Repo, filepath.Base(filepath.Dir(b.Repo))), fileKey(b.Name, b.Name)+".json"), nil
}

// Read returns the branch's list, empty when nothing is recorded yet.
func Read(b Branch) (*List, error) {
	path, err := b.path()
	if err != nil {
		return nil, err
	}
	list, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &List{Repo: b.Repo, Branch: b.Name, Next: 1, Drafts: []Draft{}}, nil
	}
	return list, err
}

func readFile(path string) (*List, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list List
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, errors.Wrapf(err, "could not read %s", path)
	}
	return &list, nil
}

// Update runs change on the branch's list with other writers locked out. It
// saves the list only if change succeeds. change can call save to store what
// it has so far, which stays stored even if it then fails.
func Update(ctx context.Context, b Branch, change func(list *List, save func() error) error) error {
	path, err := b.path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errors.Wrap(err, "could not create the drafts directory")
	}
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	lock := flock.New(path + ".lock")
	if locked, err := lock.TryLockContext(ctx, 20*time.Millisecond); !locked {
		return errors.Wrap(err, "another aviator command is using this branch's drafts")
	}
	defer func() { _ = lock.Unlock() }()

	list, err := Read(b)
	if err != nil {
		return err
	}
	save := func() error { return write(path, list) }
	if err := change(list, save); err != nil {
		return err
	}
	return save()
}

func write(path string, list *List) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".draft-*")
	if err != nil {
		return errors.Wrap(err, "could not save the drafts")
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Append(err, tmp.Close()); err != nil {
		return errors.Wrap(err, "could not save the drafts")
	}
	return errors.Wrap(os.Rename(tmp.Name(), path), "could not save the drafts")
}
