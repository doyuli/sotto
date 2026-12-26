package plugin

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strings"
)

func Origins(raw string) ([]string, error) {
	var out []string
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(",， \t\r\n", r) }) {
		if !strings.Contains(item, "://") {
			item = "https://" + item
		}
		u, err := url.Parse(item)
		if err != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return nil, denied
		}
		origin, err := originOf(u)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, origin) {
			out = append(out, origin)
		}
	}
	if len(out) > 32 {
		return nil, denied
	}
	return out, nil
}

func originOf(u *url.URL) (string, error) {
	host := strings.ToLower(u.Hostname())
	if u.User != nil || host == "" || len(host) > 253 || strings.ContainsAny(host, "*%") || strings.HasSuffix(u.Host, ":") {
		return "", denied
	}
	ip := net.ParseIP(host)
	if ip == nil && strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" {
		return "", denied
	}
	local := host == "localhost" || ip.IsLoopback() || ip.IsPrivate()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", denied
	}
	if ip != nil && !local && (!ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast()) {
		return "", denied
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// Dial the checked address directly. A public hostname must never resolve
// back to a LAN service. Private destinations require an explicit IP grant.
func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, denied
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, failed
	}
	for _, a := range ips {
		ip := a.IP
		if strings.EqualFold(host, "localhost") {
			if !ip.IsLoopback() {
				continue
			}
		} else if net.ParseIP(host) == nil {
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
		}
		c, err := new(net.Dialer).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return c, nil
		}
	}
	return nil, failed
}
