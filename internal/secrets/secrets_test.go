package secrets

import (
	"strings"
	"testing"
)

func TestSecretsAreRemoved(t *testing.T) {
	cases := map[string]string{
		"aws key":        "key is AKIAIOSFODNN7EXAMPLE in the console",
		"github token":   "ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"openai style":   "export OPENAI_KEY=sk-proj-abcdefghijklmnop1234567890",
		"slack":          "xoxb-123456789012-abcdefghijkl",
		"jwt":            "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		"bearer":         "Authorization: Bearer abcdef0123456789abcdef0123456789",
		"password label": "password: hunter2hunter2",
		"quoted value":   `api_key = "my secret value 99"`,
		"url creds":      "postgres://admin:s3cretpass@db.example.com/prod",
		"private key":    "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA\n-----END RSA PRIVATE KEY-----",
		"random run":     "value Zx9Kq2Lm8Pw4Rt6Yb1Nc3Vd5Fg7Hj0Sa2Qe4Tu6Io8 seen",
	}
	leaks := map[string]string{
		"aws key":        "AKIAIOSFODNN7EXAMPLE",
		"github token":   "ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"openai style":   "sk-proj-abcdefghijklmnop1234567890",
		"slack":          "xoxb-123456789012-abcdefghijkl",
		"jwt":            "dozjgNryP4J3jVmNHl0w5N",
		"bearer":         "abcdef0123456789abcdef0123456789",
		"password label": "hunter2hunter2",
		"quoted value":   "my secret value 99",
		"url creds":      "s3cretpass",
		"private key":    "MIIEpAIBAAKCAQEA",
		"random run":     "Zx9Kq2Lm8Pw4Rt6Yb1Nc3Vd5Fg7Hj0Sa2Qe4Tu6Io8",
	}
	for name, text := range cases {
		got, n := Scrub(text)
		if n == 0 {
			t.Errorf("%s: nothing was removed from %q", name, text)
		}
		if strings.Contains(got, leaks[name]) {
			t.Errorf("%s: secret still present in %q", name, got)
		}
		if !strings.Contains(got, Placeholder) {
			t.Errorf("%s: no placeholder in %q", name, got)
		}
	}
}

func TestOrdinaryDetailsAreKept(t *testing.T) {
	keep := []string{
		"ERROR 4471: disk quota exceeded on vol-7 at 2026-11-28 14:03",
		"commit 09eeca7d2f1a4b5c6d7e8f9a0b1c2d3e4f5a6b7c is the fix",
		"fingerprint a387e9247806f5452a8026a3dc190c3b03943b51f01916c528b237413785b663",
		"max_tokens: 4096 and total tokens: 91698",
		"e.startsWith is not a function at extension.js:46:68430",
		"/Users/someone/Documents/Quant/attachment-memory/internal/store/store.go",
		"The token count was high and the password field was empty",
		"https://code.claude.com/docs/en/hooks#stop-decision-control",
		"version 2.1.332, 417 KB, 2000x1301",
	}
	for _, text := range keep {
		got, n := Scrub(text)
		if n != 0 || got != text {
			t.Errorf("changed ordinary text:\n  in:  %q\n  out: %q", text, got)
		}
	}
}

func TestLabelIsKeptAndValueRemoved(t *testing.T) {
	got, _ := Scrub("DB_PASSWORD=verysecretvalue and user=admin")
	if !strings.Contains(got, "DB_PASSWORD=") || !strings.Contains(got, "user=admin") {
		t.Errorf("lost the label or the neighbouring text: %q", got)
	}
	if strings.Contains(got, "verysecretvalue") {
		t.Errorf("value survived: %q", got)
	}
}
