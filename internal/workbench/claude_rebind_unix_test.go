//go:build !windows

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The actual channel launch must resume the old transcript with the newly
// approved login, including conversations skipped over multiple replacements.
func TestRebindResumesOriginalClaudeTranscript(t *testing.T) {
	s, id, project := metadataFixture(t)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	// Run the shipped account helper against a CLI fixture, through the SSH transport.
	helper, err := filepath.Abs("../cage/claude-account.py")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, ".local/bin")
	if err = os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	cli := `#!/bin/sh
test "$1 $2" = "auth status" || exit 1
printf '{"configDirectory":"%s","loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"%s","orgId":"team"}' "$CLAUDE_CONFIG_DIR" "$(cat "$HOME/email")"
`
	if err = os.WriteFile(filepath.Join(bin, "claude"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(helper, filepath.Join(home, "account.py")); err != nil {
		t.Fatal(err)
	}
	mobileTestSSHRewrite(t, s, home, []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/local/bin"}, func(command string) string {
		return strings.ReplaceAll(command, "/usr/local/libexec/claude-account", "/usr/bin/python3 ./account.py")
	})
	a := claudeAccount{ID: strings.Repeat("a", 24), ProfileID: strings.Repeat("b", 24), Email: "one@example.test", Status: "ready", Source: "managed", Label: "Work", Enabled: true}
	if err := s.saveClaudeAccounts(claudeAccountList{Accounts: []claudeAccount{a}}); err != nil {
		t.Fatal(err)
	}
	record, err := s.mobileCLI.record(s.profile, id)
	if err != nil {
		t.Fatal(err)
	}
	record.Account = claudeSelection{ID: a.ID, GuestID: a.ProfileID, Subject: a.subject()}
	record.GuestConfig = "/home/user/.local/share/workbench/claude-accounts/" + a.ProfileID + "/config"
	record.Resume = true
	if err := writePrivate(mobileRecordPath(s.profile, id), record); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"two@example.test", "three@example.test"} {
		if err := os.WriteFile(filepath.Join(home, "email"), []byte(email), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.confirmClaudeLogin(t.Context(), a.ID); err != nil {
			t.Fatal(err)
		}
		panel, _, err := s.claudePanelView(t.Context())
		if err != nil || panel.Replacement == nil || panel.Replacement.Email != email {
			t.Fatalf("no login confirmation: %+v %v", panel, err)
		}
		if _, err := s.rebindClaudeAccount(t.Context(), claudeAccountInput{ID: a.ID, Action: "rebind", Identity: panel.Replacement.Identity}); err != nil {
			t.Fatal(err)
		}
	}
	script, resumed, err := s.prepareTerminalConversation(project, record.Account, id, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if resumed.CLIID != record.CLIID || resumed.GuestConfig != record.GuestConfig || resumed.Account.GuestID != a.ProfileID || !strings.Contains(script, `"resume":"`+record.CLIID+`"`) || !strings.Contains(script, "ACCOUNT_SUBJECT="+claudeIdentityHash("three@example.test", "team")) || strings.Contains(script, a.subject()) {
		t.Fatalf("unexpected resumed session: %s", script)
	}
}
