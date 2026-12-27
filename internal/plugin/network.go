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

// WithOrigins adds the already validated origins of an explicit service edit
// or an approved request, without parsing the stored list once per address.
func (g Grant) WithOrigins(origins ...string) (Grant, error) {
	allowed, err := Origins(g.Network)
	if err != nil {
		return g, err
	}
	g.Network, err = formatOrigins(append(allowed, origins...))
	return g, err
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
				item = "https://" + item
			}
			u, err := url.Parse(item)
			if err != nil {
				return nil, denied
			}
			afterPath = u.Path != "" && u.Path != "/"
			hasSuffix := u.ForceQuery || u.RawQuery != "" || strings.Contains(item, "#")
			if !endpoints && (afterPath || hasSuffix) {
				return nil, denied
			}
			origin, err := originOf(u)
			if err != nil {
				return nil, err
			}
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

var endpointKey = strings.NewReplacer("_", "", "-", "")

// Only explicit address fields participate. A prompt, model or arbitrary
// text containing a URL cannot silently extend network access.
func (p *Package) Endpoints(key, value string) []string {
	if p.Settings[key].Type != "text" {
		return nil
	}
	switch strings.ToLower(endpointKey.Replace(key)) {
	case "url", "apiurl", "baseurl", "apibaseurl", "endpoint", "apiendpoint":
	default:
		return nil
	}
	// DeepLX accepts a comma-separated list. Never infer a host from a
	// fragment of an address or a signed query.
	var out []string
	for item := range strings.SplitSeq(value, ",") {
		u, err := url.Parse(strings.TrimSpace(item))
		if err != nil {
			break
		}
		origin, err := originOf(u)
		if err != nil {
			break
		}
		if !slices.Contains(out, origin) {
			out = append(out, origin)
		}
		if len(out) > maxOrigins || u.ForceQuery || u.RawQuery != "" || strings.Contains(item, "#") {
			break
		}
	}
	return out
}

func (p *Package) EditedEndpoints(before, after Values) []string {
	if before == after {
		return nil
	}
	prev, next := before.Map(), after.Map()
	var out []string
	for _, key := range p.Fields() {
		field := p.Settings[key]
		value := field.Value(next, key)
		if value == field.Value(prev, key) {
			continue
		}
		out = append(out, p.Endpoints(key, value)...)
	}
	return out
}

func (p *Package) SuggestedNetwork() string {
	origins := slices.Clone(p.Permissions.Network)
	if p.Source == SourceBob {
		for _, k := range p.Fields() {
			v, _ := p.Settings[k].Default.(string)
			origins = append(origins, p.Endpoints(k, v)...)
		}
	}
	return strings.Join(origins, ", ")
}
