package execution

import (
	"errors"
	"net/url"
	"strings"
)

// BaseURLRule identifies aliases of the same provider endpoint without an RPC
// per candidate. The default is public plugin metadata, never account data.
// A zero rule compares configured values literally.
type BaseURLRule struct {
	Default        string `json:"default,omitempty"`
	OptionalSuffix string `json:"optional_suffix,omitempty"`
}

func (r BaseURLRule) validate() error {
	if r == (BaseURLRule{}) {
		return nil
	}
	u, err := url.Parse(r.Default)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ws" && u.Scheme != "wss") {
		return errors.New("invalid public default base URL")
	}
	if s := r.OptionalSuffix; s != "" && (len(s) < 2 || s[0] != '/' || strings.ContainsAny(s[1:], "/?#\\ \r\n")) {
		return errors.New("invalid optional base URL suffix")
	}
	return nil
}

// Key is only an equality key; it is not an upstream address.
func (r BaseURLRule) Key(configured string) string {
	if r == (BaseURLRule{}) {
		return configured
	}
	if configured == "" {
		configured = r.Default
	}
	return strings.TrimSuffix(strings.TrimRight(configured, "/"), r.OptionalSuffix)
}
