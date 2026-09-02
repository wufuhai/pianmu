package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveDefaults(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.PanDir != "/新影视资源库小能储存文件夹" {
		t.Fatalf("pan dir: %q", s.PanDir)
	}
	wantSave := filepath.Join(dir, "downloads")
	if s.SaveDir != wantSave {
		t.Fatalf("save dir: got %q want %q", s.SaveDir, wantSave)
	}
	s.PanDir = "/custom"
	if err := Save(dir, s); err != nil {
		t.Fatal(err)
	}
	s2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.PanDir != "/custom" {
		t.Fatalf("reload pan: %q", s2.PanDir)
	}
}

func TestMergeEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIANMU_NAS_PAN_DIR", "/from-env")
	s := MergeEnv(dir)
	if s.PanDir != "/from-env" {
		t.Fatalf("env override: %q", s.PanDir)
	}
}

func TestSaveCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	if err := Save(dir, Defaults(dir)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(dir)); err != nil {
		t.Fatal(err)
	}
}
