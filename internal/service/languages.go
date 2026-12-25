package service

// LanguageCodes maps app codes to wire values. Providers share these tables
// across requests and must treat them as read-only.
type LanguageCodes struct {
	Source    map[string]string
	Target    map[string]string                // nil reuses Source
	AllowPair func(source, target string) bool // optional restriction on app codes
}

// Resolve is shared by preflight and request encoding. Only an unspecified
// source can default to auto. Some protocols encode auto by omitting a field,
// so an empty wire value is different from a missing mapping.
func (c LanguageCodes) Resolve(source, target string) (from, to string, ok bool) {
	if source == "" {
		source = "auto"
	}
	if target == "" || target == "auto" {
		return "", "", false
	}
	targets := c.Target
	if targets == nil {
		targets = c.Source
	}
	from, srcOK := c.Source[source]
	to, dstOK := targets[target]
	if !srcOK || !dstOK || (c.AllowPair != nil && !c.AllowPair(source, target)) {
		return "", "", false
	}
	return from, to, true
}
