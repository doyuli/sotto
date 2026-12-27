package plugin

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"sotto/internal/usermessage"
)

const maxOrigins = 32

// AllOrigins is a local grant, never a manifest suggestion or a request URL.
const AllOrigins = "*"

func AllowsOrigin(origins []string, origin string) bool {
	host, https := strings.CutPrefix(origin, "https://")
	for _, rule := range origins {
		if rule == AllOrigins || rule == origin {
			return true
		}
		// Canonical origins include non-default ports. Match the leading dot
		// too, so neither the apex nor a sibling like badexample.com matches.
		suffix, wildcard := strings.CutPrefix(rule, "https://*.")
		if wildcard && https && len(host) > len(suffix)+1 && strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// An update may retain or remove manual wildcards, but never introduce one.
func AddsWildcard(previous string, origins []string) bool {
	before := strings.Split(previous, ", ")
	return slices.ContainsFunc(origins, func(rule string) bool {
		return strings.Contains(rule, "*") && !slices.Contains(before, rule)
	})
}

// A permissions dialog can stay open while a running plugin receives a
// permanent grant. Apply only the changes made against the displayed list.
type NetworkEdit struct {
	Original string
	Value    string
}

func (e NetworkEdit) Merge(current string) (string, error) {
	edited, err := NetworkInput(e.Value)
	if err != nil {
		return "", err
	}
	if current == e.Original {
		return formatOrigins(edited)
	}
	before, err := Origins(e.Original)
	if err != nil {
		return "", err
	}
	allowed, err := Origins(current)
	if err != nil {
		return "", err
	}
	allowed = slices.DeleteFunc(allowed, func(o string) bool {
		return slices.Contains(before, o) && !slices.Contains(edited, o)
	})
	for _, o := range edited {
		if !slices.Contains(before, o) {
			allowed = append(allowed, o)
		}
	}
	return formatOrigins(allowed)
}

func formatOrigins(origins []string) (string, error) {
	slices.Sort(origins)
	origins = slices.Compact(origins)
	if len(origins) > maxOrigins {
		return "", tooManyOrigins
	}
	return strings.Join(origins, ", "), nil
}

var tooManyOrigins = usermessage.New("每个插件最多允许访问 32 个地址")

func Origins(raw string) ([]string, error) {
	return parseOrigins(raw, false)
}

// Unlike editor text, one array element must never grant multiple destinations.
func singleOrigin(raw string) (string, error) {
	if strings.ContainsAny(raw, ",， \r\n\t") {
		return "", denied
	}
	list, err := Origins(raw)
	if err != nil || len(list) != 1 {
		return "", denied
	}
	return list[0], nil
}

// NetworkInput accepts pasted endpoints only in the editor. Manifests and
// saved permissions must still contain origins, never paths or API tokens.
func NetworkInput(raw string) ([]string, error) {
	origins, err := parseOrigins(raw, true)
	if err == denied {
		if strings.Contains(raw, AllOrigins) {
			return nil, usermessage.New("通配符格式无效，请使用 *.example.com 匹配子域名，或用 * 允许所有地址")
		}
		return nil, usermessage.New("请输入 HTTPS 域名，或带协议和端口的本机、内网 IP 地址")
	}
	return origins, err
}

func parseOrigins(raw string, endpoints bool) ([]string, error) {
	var out []string
	for _, group := range strings.Fields(raw) {
		afterPath := false
		for _, item := range strings.FieldsFunc(group, func(r rune) bool { return r == ',' || r == '，' }) {
			if !strings.Contains(item, "://") {
				// A comma inside a pasted URL can precede another path
				// segment. Require a space or a scheme to start a new host.
				if afterPath {
					break
				}
				if item != AllOrigins {
					item = "https://" + item
				}
			}
			origin, path, hasSuffix, err := parseRule(item, endpoints)
			if err != nil {
				return nil, err
			}
			afterPath = path
			if !slices.Contains(out, origin) {
				out = append(out, origin)
				if len(out) > maxOrigins {
					return nil, tooManyOrigins
				}
			}
			// Signed queries and fragments can themselves contain URLs.
			if hasSuffix {
				break
			}
		}
	}
	return out, nil
}

// Wildcards are permission syntax only. The transport still validates every
// request as a concrete URL using originOf.
func parseRule(item string, endpoints bool) (origin string, path, suffix bool, err error) {
	if item == AllOrigins {
		return AllOrigins, false, false, nil
	}
	u, err := url.Parse(item)
	if err != nil {
		return "", false, false, denied
	}
	path = u.Path != "" && u.Path != "/"
	suffix = u.ForceQuery || u.RawQuery != "" || strings.Contains(item, "#")
	if !endpoints && (path || suffix) {
		return "", false, false, denied
	}
	var wildcard bool
	u.Host, wildcard = strings.CutPrefix(u.Host, "*.")
	if wildcard {
		domain := u.Hostname()
		// Numeric suffixes such as *.0.0.1 would also match IP literals.
		if u.Scheme != "https" || !strings.Contains(domain, ".") || strings.Trim(domain, "0123456789.") == "" {
			return "", false, false, denied
		}
		for label := range strings.SplitSeq(domain, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return "", false, false, denied
			}
		}
	}
	origin, err = originOf(u)
	if wildcard && err == nil {
		origin = "https://*." + strings.TrimPrefix(origin, "https://")
	}
	return origin, path, suffix, err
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
	port := u.Port()
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", denied
		}
		port = strconv.Itoa(int(n))
		if u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80" {
			port = ""
		}
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

// Dial the checked address directly. A public hostname must never resolve
// back to a LAN service, even with a wildcard grant.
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
