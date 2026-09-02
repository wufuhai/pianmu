package pathx

import (
	"errors"
	"path"
	"strings"
	"unicode"
)

var ErrRelEmpty = errors.New("相对路径为空，拒绝转存整个分享")

var mediaExt = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".m2ts": true,
	".iso": true, ".rmvb": true, ".wmv": true, ".mov": true, ".flv": true,
	".webm": true, ".m4v": true, ".mpg": true, ".mpeg": true, ".vob": true,
	".strm": true,
}

func LooksLikeMediaFile(name string) bool {
	return mediaExt[strings.ToLower(path.Ext(name))]
}

func ParseShareID(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, key := range []string{"alipan.com/s/", "aliyundrive.com/s/"} {
		if i := strings.Index(s, key); i >= 0 {
			s = s[i+len(key):]
			break
		}
	}
	s = strings.TrimPrefix(s, "/")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return s
}

type RelTarget struct {
	Dirs       []string
	Last       string
	LastIsFile bool
}

func ParseRel(rel string) (RelTarget, error) {
	rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
	if rel == "" {
		return RelTarget{}, ErrRelEmpty
	}
	parts := strings.Split(rel, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return RelTarget{}, ErrRelEmpty
	}
	last := out[len(out)-1]
	return RelTarget{
		Dirs:       out[:len(out)-1],
		Last:       last,
		LastIsFile: LooksLikeMediaFile(last),
	}, nil
}

func JoinPan(parts ...string) string {
	var bits []string
	for _, p := range parts {
		p = strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")
		if p != "" {
			bits = append(bits, p)
		}
	}
	return "/" + strings.Join(bits, "/")
}

func FolderName(title, rel string) string {
	title = strings.TrimSpace(title)
	if title != "" {
		return SafeName(title)
	}
	t, err := ParseRel(rel)
	if err != nil {
		return "未命名"
	}
	name := t.Last
	if t.LastIsFile {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	if name == "" {
		return "未命名"
	}
	return SafeName(name)
}

func SafeName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b.WriteByte('_')
		default:
			if unicode.IsControl(r) {
				continue
			}
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.Trim(out, ".")
	if out == "" {
		return "未命名"
	}
	runes := []rune(out)
	if len(runes) > 80 {
		out = string(runes[:80])
	}
	return out
}
