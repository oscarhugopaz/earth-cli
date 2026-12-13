// Package skill installs the portable Earth agent skill bundled with the CLI.
package skill

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed SKILL.md
var content []byte

// Target returns the shared global skill directory for the current user.
func Target(home string) (string, error) {
	if home == "" {
		return "", fmt.Errorf("cannot determine user home directory")
	}
	return filepath.Join(home, ".agents", "skills", "earth"), nil
}

// Result describes one installed SKILL.md: installed, updated, or unchanged.
type Result struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// Install writes the embedded skill into dir. Identical files are left
// untouched; different content requires force. Other files in dir are never
// modified.
func Install(dir string, force bool) (Result, error) {
	if err := checkDirectories(dir, false); err != nil {
		return Result{}, err
	}
	path := filepath.Join(dir, "SKILL.md")
	status := "installed"
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return Result{}, fmt.Errorf("refusing non-regular skill file %q", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return Result{}, err
		}
		if bytes.Equal(data, content) {
			return Result{Path: path, Status: "unchanged"}, nil
		}
		if !force {
			return Result{}, fmt.Errorf("skill %q has different content; use --force to replace it", path)
		}
		status = "updated"
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}
	if err := writeSkill(dir, force); err != nil {
		return Result{}, fmt.Errorf("install %q: %w", path, err)
	}
	return Result{Path: path, Status: status}, nil
}

// checkDirectories rejects symlinks and non-directories rather than writing
// through them, including with --force.
func checkDirectories(dir string, create bool) error {
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := checkDirectories(parent, create); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil
		}
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink or non-directory %q", dir)
	}
	return nil
}

func writeSkill(dir string, force bool) error {
	if err := checkDirectories(dir, true); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := ".earth-skill-" + rand.Text()
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, writeErr := file.Write(content)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if force {
		return root.Rename(tmp, "SKILL.md")
	}
	// Link is exclusive: a file created after preflight is not overwritten.
	return root.Link(tmp, "SKILL.md")
}
