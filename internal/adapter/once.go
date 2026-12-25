package adapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const repeatWindow = 30 * time.Second

// FirstToSpeak reports whether no other copy of this hook has just spoken for
// the same event, since an agent runs a user's hook and the repo's side by
// side. It is true whenever that can't be told: a repeat beats silence.
func FirstToSpeak(agentID, subcommand string, payload []byte) bool {
	if len(bytes.TrimSpace(payload)) == 0 {
		return true
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return true
	}
	dir := filepath.Join(cache, "aviator", "hooks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return true
	}
	path := filepath.Join(dir, agentID+"-"+subcommand)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	lock := flock.New(path + ".lock")
	if locked, _ := lock.TryLockContext(ctx, 10*time.Millisecond); !locked {
		return true
	}
	defer func() { _ = lock.Unlock() }()

	sum := sha256.Sum256(payload)
	event := hex.EncodeToString(sum[:])
	last, _ := os.ReadFile(path)
	if stat, err := os.Stat(path); err == nil && string(last) == event && time.Since(stat.ModTime()) < repeatWindow {
		return false
	}
	_ = os.WriteFile(path, []byte(event), 0o600)
	return true
}
