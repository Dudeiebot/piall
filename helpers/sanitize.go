package helpers

import (
	"regexp"
	"strings"
)

var (
	urlPattern    = regexp.MustCompile(`https?://[^\s"']+`)
	ipPattern     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
	lookupPattern = regexp.MustCompile(`\blookup [^\s:]+`)
)

// RedactEndpoint strips URLs, ip:port pairs, DNS lookup targets and any extra
// hosts from health-check error messages, so the endpoints being pinged are
// never exposed to dashboard users. Admin emails keep the full error.
func RedactEndpoint(msg string, hosts ...string) string {
	if msg == "" {
		return msg
	}
	msg = urlPattern.ReplaceAllString(msg, "[endpoint]")
	msg = ipPattern.ReplaceAllString(msg, "[host]")
	msg = lookupPattern.ReplaceAllString(msg, "lookup [host]")
	for _, h := range hosts {
		if h != "" {
			msg = strings.ReplaceAll(msg, h, "[host]")
		}
	}
	return msg
}
