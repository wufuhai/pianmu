package web

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func publicMode() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("PIANMU_PUBLIC")))
	return v == "1" || v == "true" || v == "yes"
}

func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return true
	}
	return false
}

func parseHostIP(hostport string) net.IP {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return net.ParseIP(host)
	}
	return net.ParseIP(hostport)
}

func requestIPs(r *http.Request) []net.IP {
	var out []net.IP
	if ip := parseHostIP(r.RemoteAddr); ip != nil {
		out = append(out, ip)
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			if ip := net.ParseIP(strings.TrimSpace(part)); ip != nil {
				out = append(out, ip)
			}
		}
	}
	return out
}

func privateSource(r *http.Request) bool {
	for _, ip := range requestIPs(r) {
		if isPrivateIP(ip) {
			return true
		}
	}
	return false
}

func sameOrigin(r *http.Request) bool {
	host := r.Host
	check := func(raw string) bool {
		if raw == "" {
			return false
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return false
		}
		return strings.EqualFold(u.Host, host)
	}
	if o := r.Header.Get("Origin"); o != "" {
		return check(o)
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		return check(ref)
	}
	return false
}

func (s *Server) canManage(r *http.Request) bool {
	if s.Public {
		return false
	}
	return privateSource(r)
}

func (s *Server) allowExclude(r *http.Request) bool {
	return s.canManage(r)
}
