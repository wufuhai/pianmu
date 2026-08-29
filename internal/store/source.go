package store

import (
	"regexp"
	"strconv"
	"strings"
)

var qualityRe = regexp.MustCompile(`(?i)(2160p|4k(?:remux)?|1080p|720p|480p)`)

func SourceFromIndex(filename, category, itemPath string) string {
	blob := strings.ToLower(filename + "\n" + category + "\n" + itemPath)
	switch {
	case strings.Contains(blob, "115"):
		return "115"
	case strings.Contains(blob, "pikpak"):
		return "pikpak"
	case strings.Contains(blob, "quark") || strings.Contains(itemPath, "夸克"):
		return "quark"
	default:
		return "aliyun"
	}
}

func PosterThumb(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || !strings.HasPrefix(u, "http") {
		return ""
	}
	u = strings.Replace(u, "/photo/l/", "/photo/s_ratio_poster/", 1)
	u = strings.Replace(u, "/photo/raw/", "/photo/s_ratio_poster/", 1)
	u = strings.Replace(u, "/photo/m/", "/photo/s_ratio_poster/", 1)
	return u
}

func ValidRating(s string) bool {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && n >= 0 && n <= 10
}

func SourceLabel(source string) string {
	switch source {
	case "115":
		return "115"
	case "pikpak":
		return "PikPak"
	case "quark":
		return "夸克"
	default:
		return "阿里云"
	}
}

func QualityFromPath(itemPath string) string {
	m := qualityRe.FindString(itemPath)
	if m == "" {
		return ""
	}
	switch strings.ToLower(m) {
	case "2160p", "4k", "4kremux":
		if strings.Contains(strings.ToLower(itemPath), "remux") {
			return "4K REMUX"
		}
		return "4K"
	case "1080p":
		if strings.Contains(strings.ToLower(itemPath), "remux") {
			return "1080p REMUX"
		}
		return "1080p"
	case "720p":
		return "720p"
	case "480p":
		return "480p"
	default:
		return strings.ToUpper(m)
	}
}
