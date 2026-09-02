package alicfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// LoginInfo 仅用于管理页展示，不含 token。
type LoginInfo struct {
	ConfigExists bool   `json:"config_exists"`
	LoggedIn     bool   `json:"logged_in"`
	Nickname     string `json:"nickname,omitempty"`
	HasWebAPI    bool   `json:"has_webapi"`
	HasOpenAPI   bool   `json:"has_openapi"`
	Message      string `json:"message,omitempty"`
}

func LoginStatus(configDir string) LoginInfo {
	p := filepath.Join(configDir, "aliyunpan_config.json")
	info := LoginInfo{}
	if _, err := os.Stat(p); err != nil {
		info.Message = "尚未登录：配置目录下无 aliyunpan_config.json"
		return info
	}
	info.ConfigExists = true
	b, err := os.ReadFile(p)
	if err != nil {
		info.Message = "无法读取配置"
		return info
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		info.Message = "配置格式无效"
		return info
	}
	uid := strings.TrimSpace(f.ActiveUID)
	var u *User
	for i := range f.UserList {
		if f.UserList[i].UserID == uid || uid == "" {
			u = &f.UserList[i]
			if f.UserList[i].UserID == uid {
				break
			}
		}
	}
	if u == nil {
		info.Message = "配置中无有效用户"
		return info
	}
	info.LoggedIn = true
	info.Nickname = strings.TrimSpace(u.Nickname)
	if u.WebAPIToken != nil && u.WebAPIToken.AccessToken != "" {
		info.HasWebAPI = true
	}
	if u.OpenAPIToken != nil && u.OpenAPIToken.AccessToken != "" {
		info.HasOpenAPI = true
	}
	switch {
	case !info.HasWebAPI && !info.HasOpenAPI:
		info.Message = "未登录或 token 已清空，请在 NAS 上对官方 aliyunpan 执行 login（授权 + 扫码两次）"
	case !info.HasWebAPI:
		info.Message = "缺少网页 API token：单条转存需要 Web API，请再 login 一次"
	case !info.HasOpenAPI:
		info.Message = "缺少 OpenAPI token，请再 login 一次"
	default:
		if info.Nickname != "" {
			info.Message = "已登录：" + info.Nickname
		} else {
			info.Message = "已登录"
		}
	}
	return info
}
