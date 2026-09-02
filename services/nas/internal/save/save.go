package save

import (
	"fmt"
	"time"

	"github.com/tickstep/aliyunpan-api/aliyunpan_open"
	"github.com/tickstep/aliyunpan-api/aliyunpan_open/openapi"
	"github.com/tickstep/aliyunpan-api/aliyunpan_web"

	"pianmu-nas/internal/alicfg"
	"pianmu-nas/internal/pathx"
	"pianmu-nas/internal/sharewalk"
)

type Result struct {
	PanPath  string
	FolderID string
}

func One(cfg *alicfg.Active, panRoot, folderName string, shareID, sharePwd string, item *sharewalk.Item) (*Result, error) {
	if item == nil || item.FileID == "" {
		return nil, fmt.Errorf("empty share item")
	}
	driveID := cfg.DriveID()
	if driveID == "" {
		return nil, fmt.Errorf("no resource drive id")
	}
	panPath := pathx.JoinPan(panRoot, folderName)

	open := aliyunpan_open.NewOpenPanClient(openapi.ApiConfig{
		TicketId:     cfg.User.TicketID,
		UserId:       cfg.User.UserID,
		ClientId:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
	}, openapi.ApiToken{
		AccessToken: cfg.User.OpenAPIToken.AccessToken,
		ExpiredAt:   cfg.User.OpenAPIToken.Expired,
	}, nil)

	mkdir, err := open.MkdirByFullPath(driveID, panPath)
	if err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", panPath, err)
	}
	parentID := ""
	if mkdir != nil {
		parentID = mkdir.FileId
	}
	if parentID == "" {
		info, e2 := open.FileInfoByPath(driveID, panPath)
		if e2 != nil || info == nil {
			return nil, fmt.Errorf("lookup dest folder %s: %v", panPath, e2)
		}
		parentID = info.FileId
	}

	web := aliyunpan_web.NewWebPanClient(aliyunpan_web.WebLoginToken{
		AccessTokenType: "Bearer",
		AccessToken:     cfg.User.WebAPIToken.AccessToken,
		ExpiresIn:       7200,
		ExpireTime:      expireCST(cfg.User.WebAPIToken.Expired),
	}, aliyunpan_web.AppLoginToken{}, aliyunpan_web.AppConfig{
		AppId:    "25dzX3vbYqktVxyX",
		DeviceId: cfg.DeviceID,
		UserId:   cfg.User.UserID,
	}, aliyunpan_web.SessionConfig{
		DeviceName: nonempty(cfg.DeviceName, "Chrome浏览器"),
		ModelName:  "Windows网页版",
	})
	if _, e := web.CreateSession(nil); e != nil {
		// 设备数满时仍尝试转存
	}

	tok, e := web.GetShareToken(shareID, sharePwd)
	if e != nil || tok == nil || tok.ShareToken == "" {
		return nil, fmt.Errorf("get share token: %v", e)
	}

	params := []*aliyunpan_web.FileSaveParam{{
		ShareID:        shareID,
		FileId:         item.FileID,
		AutoRename:     false,
		ToDriveId:      driveID,
		ToParentFileId: parentID,
	}}
	res, e := web.FileCopy(tok.ShareToken, params)
	if e != nil {
		return nil, fmt.Errorf("file copy: %w", e)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("file copy: empty result")
	}
	itemRes := res[0]
	if itemRes.AsyncTaskId != "" {
		if err := waitAsync(web, tok.ShareToken, itemRes.AsyncTaskId); err != nil {
			return nil, err
		}
	} else if itemRes.Status != 0 && itemRes.Status != 201 && itemRes.Status != 200 {
		return nil, fmt.Errorf("file copy status %d", itemRes.Status)
	}

	return &Result{PanPath: panPath, FolderID: parentID}, nil
}

func waitAsync(web *aliyunpan_web.WebPanClient, shareToken, taskID string) error {
	deadline := time.Now().Add(20 * time.Minute)
	for time.Now().Before(deadline) {
		out, err := web.AsyncTaskGet(shareToken, []string{taskID})
		if err != nil {
			return fmt.Errorf("async task: %w", err)
		}
		if len(out) > 0 && out[0].Success {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("async copy timeout")
}

func expireCST(unix int64) string {
	if unix <= 0 {
		return ""
	}
	cz := time.FixedZone("CST", 8*3600)
	return time.Unix(unix, 0).In(cz).Format("2006-01-02 15:04:05")
}

func nonempty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
