package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

func TestClaudeGroupRefreshesCappedSpare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	oldAllowances := allowances
	allowances = provider.Allowances
	t.Cleanup(func() { allowances = oldAllowances })
	for _, tc := range []struct {
		name       string
		used       string
		reads      string
		wantStatus int
	}{
		{"room left", "20", "", 200},
		{"at cap", "85", "", 429},
		{"unreadable", "unknown", "", 429},
		{"read only when asked", "20", "asked", 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			if tc.reads != "" {
				config := settings.Load()
				config.QuotaReads = tc.reads
				if err := settings.Save(config); err != nil {
					t.Fatal(err)
				}
			}
			name := strings.ReplaceAll(tc.name, " ", "-")
			primary, spare := "primary-"+name+"@example.com", "spare-"+name+"@example.com"
			home := os.Getenv("HOME")
			write := func(path string, value any) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, mustJSON(value), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			oauth := func(token string) map[string]any {
				return map[string]any{"claudeAiOauth": map[string]any{
					"accessToken": token, "refreshToken": "r-" + token,
					"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "max",
				}}
			}
			write(filepath.Join(home, ".claude", ".credentials.json"), oauth("tok-primary"))
			write(filepath.Join(home, ".claude.json"), map[string]any{"oauthAccount": map[string]any{"emailAddress": primary, "accountUuid": "primary"}})
			write(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), []map[string]any{
				{"agent": "claude", "user": spare, "on": true, "plan": "max", "seen": time.Now(), "auth": oauth("tok-spare"),
					"profile": map[string]any{"emailAddress": spare, "accountUuid": "spare"}},
			})
			bin := t.TempDir()
			resets := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
			testenv.Program(t, filepath.Join(bin, "claude"), `#!/bin/sh
case "$1" in auth) exit 1;; esac
creds="${CLAUDE_CONFIG_DIR:-$HOME/.claude}/.credentials.json"
if [ "$2" = "/usage" ]; then
  if grep -q tok-spare "$creds" && [ "`+tc.used+`" != unknown ]; then
    echo '{"type":"result","result":"Current session: `+tc.used+`% used"}'
  else
    echo '{"type":"result","is_error":true,"result":"usage unavailable"}'
  fi
  exit 0
fi
while read -r line; do
  if grep -q tok-spare "$creds"; then
    echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
    echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"answered by spare"}}}'
    echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
    echo '{"type":"stream_event","event":{"type":"message_stop"}}'
    echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
  else
    echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"five_hour","resetsAt":`+resets+`}}'
    echo '{"type":"result","subtype":"success","is_error":true,"result":"You have hit your 5-hour limit"}'
  fi
done
`)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			provider.ForgetAccounts()
			t.Cleanup(provider.ForgetAccounts)
			if err := provider.SetAccountCap("claude", spare, 85); err != nil {
				t.Fatal(err)
			}
			if err := provider.SetCapCareful("claude", true); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{Name: "Claude spare", Members: []string{"claude/claude-sonnet-5"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}

			s := New()
			t.Cleanup(s.subscription.abortAll)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/claude-spare","max_tokens":100,"messages":[{"role":"user","content":"hello"}]}`))
			s.Handler().ServeHTTP(rec, req)
			answered := strings.Contains(rec.Body.String(), "answered by spare")
			if rec.Code != tc.wantStatus || answered != (tc.wantStatus == 200) {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
