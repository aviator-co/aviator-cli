package update

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/config"
	"golang.org/x/mod/semver"
)

const (
	wingetID     = "Aviator.AviatorCLI"
	scriptMethod = "the install script"
)

// method is how this binary was installed, and the command that upgrades it.
type method struct {
	name    string
	command string
	lags    bool
}

func detect() method {
	if config.GoInstallVersion() != "" {
		return method{name: "go install", command: "go install github.com/aviator-co/aviator-cli/cmd/aviator@latest"}
	}
	exe := executable()
	switch {
	case exe == "":
		return method{}
	case brewFormula(exe) != "":
		return method{name: "Homebrew", command: "brew update && brew upgrade aviator-co/tap/" + brewFormula(exe)}
	case (semver.Prerelease(config.Version) == "" || isNightly()) && inLocalBin(exe):
		return method{name: scriptMethod, command: "aviator upgrade"}
	case strings.Contains(strings.ToLower(exe), `\winget\packages\`):
		return method{name: "winget", command: "winget upgrade --id " + wingetID, lags: true}
	case exe == "/usr/bin/aviator" && fileExists("/var/lib/dpkg/info/aviator-cli.list"):
		return method{name: "apt", command: "sudo apt-get update && sudo apt-get install --only-upgrade aviator-cli"}
	case exe == "/usr/bin/aviator" && exec.CommandContext(context.Background(), "rpm", "-q", "aviator-cli").Run() == nil:
		return method{name: "yum", command: "sudo yum update aviator-cli"}
	}
	return method{}
}

// Hint returns how to upgrade this binary when `aviator upgrade` can't do it itself.
func Hint() string {
	m := detect()
	hint := "to upgrade, " + instructions(m, latestVersion())
	if m.name != "" {
		hint = "it was installed with " + m.name + "; " + hint
	}
	return hint
}

// ScriptInstalled reports whether this binary was installed by the install scripts.
func ScriptInstalled() bool {
	return detect().name == scriptMethod
}

// RunInstallScript installs the latest release in this build's channel, with the terminal attached.
func RunInstallScript(ctx context.Context, latest string) error {
	channel, scriptURL := "stable", releasesURL+"/latest/download/install"
	if isNightly() {
		if latest == "" {
			return errors.New("couldn't find the newest nightly on GitHub")
		}
		channel, scriptURL = "nightly", releasesURL+"/download/"+latest+"/install"
	}
	if err := os.Setenv("AVIATOR_RELEASE_CHANNEL", channel); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return run(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
			"irm "+scriptURL+".ps1 | iex")
	}
	f, err := os.CreateTemp("", "aviator-install-*.sh")
	if err != nil {
		return err
	}
	_ = f.Close()
	defer os.Remove(f.Name())
	return run(ctx, "sh", "-c", `curl -fsSL "$1" -o "$2" && sh "$2"`, "sh", scriptURL+".sh", f.Name())
}

func run(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

func inLocalBin(exe string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(home, ".local", "bin"))
	return err == nil && strings.EqualFold(filepath.Dir(exe), dir)
}

func executable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	return exe
}

// brewFormula returns the Homebrew formula this binary was installed from, or "" if none.
func brewFormula(exe string) string {
	_, keg, ok := strings.Cut(exe, "/Cellar/")
	if !ok {
		return ""
	}
	formula, _, _ := strings.Cut(keg, "/")
	return formula
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
