package skill

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTarget(t *testing.T) {
	home := t.TempDir()
	dir, err := Target(home)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, ".agents", "skills", "earth") {
		t.Fatalf("dir=%q", dir)
	}
	if _, err := Target(""); err == nil {
		t.Fatal("missing home accepted")
	}
}

func TestInstallAndUpdate(t *testing.T) {
	dir, err := Target(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result, err := Install(dir, false)
	if err != nil || result.Status != "installed" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	path := filepath.Join(dir, "SKILL.md")
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("embedded content mismatch: %v", err)
	}
	before, _ := os.Stat(path)
	result, err = Install(dir, false)
	if err != nil || result.Status != "unchanged" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("identical file was rewritten")
	}
	if err := os.WriteFile(path, []byte("user edits"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, false); err == nil {
		t.Fatal("different file overwritten without force")
	}
	data, _ = os.ReadFile(path)
	if string(data) != "user edits" {
		t.Fatal("user edits lost")
	}
	extra := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(extra, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err = Install(dir, true)
	if err != nil || result.Status != "updated" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	data, _ = os.ReadFile(extra)
	if string(data) != "keep" {
		t.Fatal("extra file changed")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("temporary files remain: %v", entries)
	}
}

func TestInstallRejectsSymlinks(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	file := filepath.Join(outside, "keep.md")
	if err := os.WriteFile(file, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "linked")); err != nil {
		t.Skip(err)
	}
	if _, err := Install(filepath.Join(base, "linked", "earth"), true); err == nil {
		t.Fatal("directory symlink accepted")
	}
	dir := filepath.Join(base, "earth")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, true); err == nil {
		t.Fatal("file symlink accepted")
	}
	data, _ := os.ReadFile(file)
	if string(data) != "keep" {
		t.Fatal("symlink target modified")
	}
}

func TestBundledSkill(t *testing.T) {
	parts := strings.SplitN(string(content), "---", 3)
	if len(parts) != 3 {
		t.Fatal("missing skill frontmatter")
	}
	var front struct {
		Name        string
		Description string
	}
	if err := yaml.Unmarshal([]byte(parts[1]), &front); err != nil {
		t.Fatal(err)
	}
	if front.Name != "earth" || !strings.Contains(front.Description, "Use when") || len(front.Description) > 1024 {
		t.Fatalf("invalid metadata: %+v", front)
	}
	if lines := strings.Count(string(content), "\n"); lines >= 100 {
		t.Fatalf("skill too long: %d lines", lines)
	}
}
