package conn

import (
	"regexp"
	"sort"
	"strings"
)

const mask = "***"

var queryPasswordRE = regexp.MustCompile(`(?i)([?&]password=)[^&#]*`)

// MaskURL replaces the password of the userinfo and a `password` query value with ***,
// leaving the rest byte for byte.
func MaskURL(s string) string {
	_, rest, ok := strings.Cut(s, "://")
	if !ok {
		return s
	}
	s = maskUserinfo(s, rest)
	return queryPasswordRE.ReplaceAllString(s, "${1}"+mask)
}

func maskUserinfo(s, rest string) string {
	authEnd := strings.IndexAny(rest, "/?#")
	if authEnd < 0 {
		authEnd = len(rest)
	}
	at := strings.LastIndex(rest[:authEnd], "@")
	if at < 0 {
		return s
	}
	user, _, hasPass := strings.Cut(rest[:at], ":")
	if !hasPass {
		return s
	}
	prefix := s[:len(s)-len(rest)]
	return prefix + user + ":" + mask + rest[at:]
}

var urlUserinfoRE = regexp.MustCompile(`://([^/\s:@]*):[^/\s@]*@`)

// Redact replaces every non-empty secret and any URL userinfo password with ***.
func Redact(text string, secrets ...string) string {
	var list []string
	for _, s := range secrets {
		if s != "" {
			list = append(list, s)
		}
	}
	// longest first, so a secret that contains another is hidden whole
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	for _, s := range list {
		text = strings.ReplaceAll(text, s, mask)
	}
	return urlUserinfoRE.ReplaceAllString(text, "://$1:"+mask+"@")
}

type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// RedactError returns an error with a redacted text that still unwraps to err.
func RedactError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	return &redactedError{msg: Redact(err.Error(), secrets...), err: err}
}
