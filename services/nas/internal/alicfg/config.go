package alicfg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type File struct {
	ActiveUID  string `json:"activeUID"`
	UserList   []User `json:"userList"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	ClientID   string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type User struct {
	UserID        string `json:"userId"`
	Nickname      string `json:"nickname"`
	TicketID      string `json:"ticketId"`
	ActiveDriveID string `json:"activeDriveId"`
	DriveList     []Drive `json:"driveList"`
	WebAPIToken   *Token `json:"webapiToken"`
	OpenAPIToken  *Token `json:"openapiToken"`
}

type Drive struct {
	DriveID   string `json:"driveId"`
	DriveName string `json:"driveName"`
	DriveTag  string `json:"driveTag"`
}

type Token struct {
	AccessToken string `json:"accessToken"`
	Expired     int64  `json:"expired"`
}

type Active struct {
	User         User
	DeviceID     string
	DeviceName   string
	ClientID     string
	ClientSecret string
	ResourceDriveID string
	FileDriveID     string
}

func Load(configDir string) (*Active, error) {
	p := filepath.Join(configDir, "aliyunpan_config.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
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
		return nil, fmt.Errorf("no active user in config")
	}
	if u.WebAPIToken == nil || u.WebAPIToken.AccessToken == "" {
		return nil, fmt.Errorf("网页登录 token 为空：单条转存需要 Web API。请在 NAS 上对官方 aliyunpan 再 login 一次（授权 + 扫码两次），不要覆盖配置目录")
	}
	if u.OpenAPIToken == nil || u.OpenAPIToken.AccessToken == "" {
		return nil, fmt.Errorf("openapi token missing; re-login aliyunpan")
	}
	a := &Active{
		User:         *u,
		DeviceID:     f.DeviceID,
		DeviceName:   f.DeviceName,
		ClientID:     f.ClientID,
		ClientSecret: f.ClientSecret,
	}
	for _, d := range u.DriveList {
		switch d.DriveTag {
		case "Resource":
			a.ResourceDriveID = d.DriveID
		case "File":
			a.FileDriveID = d.DriveID
		}
	}
	return a, nil
}

func (a *Active) DriveID() string {
	if a.ResourceDriveID != "" {
		return a.ResourceDriveID
	}
	if a.User.ActiveDriveID != "" {
		return a.User.ActiveDriveID
	}
	return a.FileDriveID
}
