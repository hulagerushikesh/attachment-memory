// Package secrets removes anything shaped like a password, key or token
// from text before it is stored. It is the second guard; the first is the
// instruction to the assistant not to write secrets at all.
package secrets

import (
	"regexp"
	"strings"
)

// Placeholder replaces each removed secret. The removed text is not kept.
const Placeholder = "[secret removed]"

var whole = []*regexp.Regexp{
	// Private key blocks.
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`),
	// Cloud and service keys with a recognisable prefix.
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9\-]{10,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`),
	regexp.MustCompile(`\b[sr]k_(?:live|test)_[0-9A-Za-z]{16,}\b`),
	regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`),
	regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}\b`),
	// Signed web tokens.
	regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`),
}

// bearer keeps the word and removes the token after it.
var bearer = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=\-]{16,}`)

// urlCreds removes the user:password part of an address.
var urlCreds = regexp.MustCompile(`(://)[^/\s:@]+:[^/\s@]+@`)

// labelled keeps the label and removes the value, as in "password: hunter22".
var labelled = regexp.MustCompile(
	`(?i)((?:password|passwd|passphrase|pwd|secret|token|api[_\- ]?key|access[_\- ]?key|secret[_\- ]?key|auth[_\- ]?token|client[_\- ]?secret|private[_\- ]?key)["']?\s*[:=]\s*)("[^"\n]{4,}"|'[^'\n]{4,}'|[^\s,;]{6,})`)

// longToken finds long unbroken runs of letters and digits. Each is judged
// by looksRandom, so file names, words and commit ids are left alone.
var longToken = regexp.MustCompile(`[A-Za-z0-9+/_\-]{40,}={0,2}`)

// Scrub returns text with secrets replaced, and how many were replaced.
func Scrub(text string) (string, int) {
	count := 0
	replace := func(re *regexp.Regexp, with string) {
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			if strings.Contains(m, Placeholder) {
				return m
			}
			count++
			return re.ReplaceAllString(m, with)
		})
	}
	for _, re := range whole {
		replace(re, Placeholder)
	}
	replace(bearer, "${1}"+Placeholder)
	replace(urlCreds, "${1}"+Placeholder+"@")
	replace(labelled, "${1}"+Placeholder)
	text = longToken.ReplaceAllStringFunc(text, func(m string) string {
		if !looksRandom(m) {
			return m
		}
		count++
		return Placeholder
	})
	return text, count
}

// looksRandom is true for a long run mixing upper case, lower case and
// digits. Pure hex (commit ids, fingerprints) and plain words are kept.
func looksRandom(s string) bool {
	var upper, lower, digit, other int
	hex := true
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			upper++
			if r > 'F' {
				hex = false
			}
		case r >= 'a' && r <= 'z':
			lower++
			if r > 'f' {
				hex = false
			}
		case r >= '0' && r <= '9':
			digit++
		default:
			other++
			if r != '=' {
				hex = false
			}
		}
	}
	if hex {
		return false
	}
	if strings.ContainsAny(s, "/") && digit < 4 {
		return false // a path, not a token
	}
	return upper >= 4 && lower >= 4 && digit >= 4
}
