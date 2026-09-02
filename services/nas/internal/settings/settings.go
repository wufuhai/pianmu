package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const fileName = "settings.json"

// Settings 持久化在 PIANMU_NAS_DATA/settings.json；环境变量优先覆盖。
type Settings struct {
	ConfigDir   string `json:"config_dir"`
	Bin         string `json:"bin"`
	PanDir      string `json:"pan_dir"`
	PanFolderID string `json:"pan_folder_id"`
	SaveDir     string `json:"save_dir"`
}

func Path(dataDir string) string {
	return filepath.Join(dataDir, fileName)
}

func Defaults(dataDir string) Settings {
	return Settings{
		ConfigDir: filepath.Join(dataDir, "aliyunpan-config"),
		PanDir:    "/新影视资源库小能储存文件夹",
		SaveDir:   filepath.Join(dataDir, "downloads"),
	}
}

func Load(dataDir string) (Settings, error) {
	p := Path(dataDir)
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Defaults(dataDir), nil
		}
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, err
	}
	return s.withDefaults(dataDir), nil
}

func (s Settings) withDefaults(dataDir string) Settings {
	d := Defaults(dataDir)
	if strings.TrimSpace(s.ConfigDir) == "" {
		s.ConfigDir = d.ConfigDir
	}
	if strings.TrimSpace(s.PanDir) == "" {
		s.PanDir = d.PanDir
	}
	if strings.TrimSpace(s.SaveDir) == "" {
		s.SaveDir = d.SaveDir
	}
	return s
}

func Save(dataDir string, s Settings) error {
	s = s.withDefaults(dataDir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := Path(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(dataDir))
}

// MergeEnv 读 settings.json 后用环境变量覆盖（兼容 serve.sh 与旧部署）。
func MergeEnv(dataDir string) Settings {
	s, _ := Load(dataDir)
	s = s.withDefaults(dataDir)
	if v := strings.TrimSpace(os.Getenv("ALIYUNPAN_CONFIG_DIR")); v != "" {
		s.ConfigDir = v
	}
	if v := strings.TrimSpace(os.Getenv("PIANMU_NAS_BIN")); v != "" {
		s.Bin = v
	}
	if v := strings.TrimSpace(os.Getenv("PIANMU_NAS_PAN_DIR")); v != "" {
		s.PanDir = v
	}
	if v := strings.TrimSpace(os.Getenv("PIANMU_NAS_SAVE_DIR")); v != "" {
		s.SaveDir = v
	}
	return s
}
